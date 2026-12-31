package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Breee/wok/internal/config"
	"github.com/spf13/cobra"
)

func unlockedVault(cfg *config.Config) (string, error) {
	if cfg.Vault == nil {
		return "", fmt.Errorf("no Vault resource configured")
	}
	encrypted, err := config.ExpandHome(cfg.Vault.EncryptedDir)
	if err != nil {
		return "", err
	}
	mount, err := config.ExpandHome(cfg.Vault.MountDir)
	if err != nil {
		return "", err
	}
	_, mount, err = resolveVaultPaths(encrypted, mount)
	if err != nil {
		return "", err
	}
	kind, err := mountedType(mount)
	if err != nil {
		return "", err
	}
	if kind != "fuse.gocryptfs" {
		return "", fmt.Errorf("vault must be unlocked at %s (found filesystem %q)", mount, kind)
	}
	return mount, nil
}

// stripRootConfig removes leading root --config flags, which cobra leaves in
// args when flag parsing is disabled, and applies them to the root flag.
func stripRootConfig(cmd *cobra.Command, args []string) []string {
	for len(args) > 0 {
		var val string
		n := 0
		switch {
		case args[0] == "--config" && len(args) > 1:
			val, n = args[1], 2
		case strings.HasPrefix(args[0], "--config="):
			val, n = strings.TrimPrefix(args[0], "--config="), 1
		default:
			return args
		}
		_ = cmd.Root().PersistentFlags().Set("config", val)
		args = args[n:]
	}
	return args
}

func vaultPassageCommand(load func() (*config.Config, error)) *cobra.Command {
	return &cobra.Command{
		Use: "passage [args...]", Short: "Run Passage inside the unlocked vault",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args = stripRootConfig(cmd, args)
			cfg, err := load()
			if err != nil {
				return err
			}
			mount, err := unlockedVault(cfg)
			if err != nil {
				return err
			}
			release, err := lockVault(mount)
			if err != nil {
				return err
			}
			defer release()
			if err := checkPassageAction(filepath.Join(mount, "store"), args); err != nil {
				return err
			}
			return passageRunPQC(cmd.Context(), mount, args, os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr(), "ALLOW_ONLY_DECRYPT")
		},
	}
}

func checkPassageAction(store string, args []string) error {
	if len(args) == 0 {
		return nil
	}
	switch args[0] {
	case "edit", "generate", "mv", "move", "rename", "cp", "copy", "init", "git":
		return fmt.Errorf("passage %s can change encryption; WOK blocks it to protect hardware entries", args[0])
	case "insert", "add":
		name := ""
		for _, arg := range args[1:] {
			switch arg {
			case "-m", "--multiline", "-e", "--echo", "--":
				continue
			case "-f", "--force":
				return fmt.Errorf("overwriting is disabled to protect existing hardware entries")
			}
			if strings.HasPrefix(arg, "-") || name != "" {
				return fmt.Errorf("unsupported insert arguments; use passage insert NAME")
			}
			name = arg
		}
		path, err := secretPath(store, name)
		if err != nil {
			return err
		}
		return requireNewSecret(path)
	}
	return nil
}

func passageEnv(mount string) ([]string, error) {
	return passageEnvPQC(mount, "")
}

func passageEnvPQC(mount, pqcRequired string) ([]string, error) {
	base, err := ageEnvironmentPQC(pqcRequired)
	if err != nil {
		return nil, err
	}
	var env []string
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "PASSAGE_DIR", "PASSAGE_IDENTITIES_FILE", "PASSAGE_RECIPIENTS", "PASSAGE_RECIPIENTS_FILE", "PASSAGE_AGE":
			continue
		}
		env = append(env, entry)
	}
	return append(env, "PASSAGE_DIR="+filepath.Join(mount, "store"),
		"PASSAGE_IDENTITIES_FILE="+filepath.Join(mount, "identities"), "PASSAGE_AGE=age"), nil
}

// passageIdentities prefers connected YubiKeys while retaining the other identities as fallbacks.
func passageIdentities(ctx context.Context, mount string, args []string, stderr io.Writer) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	switch args[0] {
	case "ls", "list", "find", "search", "insert", "add", "rm", "delete", "remove", "help", "--help", "version", "--version":
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(mount, "identities"))
	if err != nil {
		return "", fmt.Errorf("read Passage identities: %w", err)
	}
	defer clear(data)
	lines := strings.Split(string(data), "\n")
	var positions []int
	var identities []string
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "AGE-PLUGIN-YUBIKEY-") {
			positions = append(positions, i)
			identities = append(identities, strings.TrimSpace(line))
		}
	}
	if len(identities) < 2 {
		return "", nil
	}
	plugin, err := agePluginPath()
	if err != nil {
		fmt.Fprintf(stderr, "Warning: cannot find age-plugin-yubikey; using registered identity order: %v\n", err)
		return "", nil
	}
	child := exec.CommandContext(ctx, plugin, "--identity")
	var warnings bytes.Buffer
	child.Stderr = &warnings
	discovered, err := child.Output()
	defer clear(discovered)
	for _, line := range strings.Split(warnings.String(), "\n") {
		if line != "" && !strings.HasPrefix(line, "Recipient: ") {
			fmt.Fprintln(stderr, line)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "Warning: cannot detect connected YubiKeys; using registered identity order: %v\n", err)
		return "", nil
	}
	connected := make(map[string]bool)
	for _, line := range strings.Split(string(discovered), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "AGE-PLUGIN-YUBIKEY-") {
			connected[line] = true
		}
	}
	ordered := append([]string(nil), identities...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return connected[ordered[i]] && !connected[ordered[j]]
	})
	changed := false
	for i, pos := range positions {
		if ordered[i] != identities[i] {
			changed = true
		}
		lines[pos] = ordered[i]
	}
	if !changed {
		return "", nil
	}
	temp, err := os.CreateTemp(mount, ".passage-identities-*")
	if err != nil {
		return "", fmt.Errorf("create temporary Passage identities: %w", err)
	}
	if _, err := io.WriteString(temp, strings.Join(lines, "\n")); err != nil {
		temp.Close()
		os.Remove(temp.Name())
		return "", fmt.Errorf("write temporary Passage identities: %w", err)
	}
	if err := temp.Close(); err != nil {
		os.Remove(temp.Name())
		return "", fmt.Errorf("close temporary Passage identities: %w", err)
	}
	return temp.Name(), nil
}

func ageEnvironment() ([]string, error) {
	return ageEnvironmentPQC("")
}

func ageEnvironmentPQC(pqcRequired string) ([]string, error) {
	if pqcRequired != "" && pqcRequired != "ALLOW_ONLY_DECRYPT" {
		return nil, fmt.Errorf("invalid age PQ policy mode")
	}
	env := os.Environ()
	path, err := agePluginPath()
	if err == nil {
		search := os.Getenv("PATH")
		if search != "" {
			search += string(os.PathListSeparator)
		}
		env = replaceEnv(env, "PATH", search+filepath.Dir(path))
	} else if !errors.Is(err, exec.ErrNotFound) {
		return nil, err
	}
	env = removeEnv(env, "AGE_PQC_WARNINGS")
	env = removeEnv(env, "AGE_PQC_REQUIRED")
	mode := pqcRequired
	if mode == "" {
		mode = "YES"
	}
	if !agePQCPolicySupported(mode) {
		return nil, fmt.Errorf("installed age cannot enforce AGE_PQC_REQUIRED=%s; refusing operation", mode)
	}
	env = append(env, "AGE_PQC_REQUIRED="+mode)
	return env, nil
}

func agePQCPolicySupported(mode string) bool {
	const classicRecipient = "age1lvyvwawkr0mcnnnncaghunadrqkmuf9e6507x9y920xxpp866cnql7dp2z"
	cmd := exec.Command("age", "-r", classicRecipient)
	env := removeEnv(os.Environ(), "AGE_PQC_WARNINGS")
	cmd.Env = replaceEnv(env, "AGE_PQC_REQUIRED", mode)
	output, err := cmd.CombinedOutput()
	return err != nil && strings.Contains(string(output), "refusing to encrypt to recipients that are not post-quantum")
}

func removeEnv(env []string, name string) []string {
	out := env[:0]
	prefix := name + "="
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return out
}

func replaceEnv(env []string, name, value string) []string {
	env = removeEnv(env, name)
	return append(env, name+"="+value)
}

func agePluginPath() (string, error) {
	path, err := exec.LookPath("age-plugin-yubikey")
	if err == nil {
		return path, nil
	}
	if !errors.Is(err, exec.ErrNotFound) {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(home, ".cargo", "bin", "age-plugin-yubikey")
	if info, err := os.Stat(candidate); err == nil {
		if !info.IsDir() && info.Mode().Perm()&0111 != 0 {
			return candidate, nil
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return "", exec.ErrNotFound
}

func vaultPolicyCommand(load func() (*config.Config, error)) *cobra.Command {
	root := &cobra.Command{Use: "policy", Short: "Preview or create Passage recipient policies (never re-encrypts entries)"}
	for _, action := range []string{"plan", "apply"} {
		root.AddCommand(&cobra.Command{
			Use: action, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				cfg, err := load()
				if err != nil {
					return err
				}
				mount, err := unlockedVault(cfg)
				if err != nil {
					return err
				}
				return reconcilePolicies(filepath.Join(mount, "store"), cfg.Vault.Passage, action == "apply", cmd.OutOrStdout())
			},
		})
	}
	return root
}

func reconcilePolicies(store string, passage *config.Passage, apply bool, out io.Writer) error {
	if passage == nil || len(passage.Recipients) == 0 {
		return fmt.Errorf("no Passage recipient policies configured")
	}
	var names []string
	for name := range passage.Recipients {
		names = append(names, name)
	}
	sort.Strings(names)
	root, err := resolvePath(store)
	if err != nil {
		return err
	}
	// Refuse symlinked stores or collection directories rather than following them.
	if root != filepath.Clean(store) {
		return fmt.Errorf("Passage store must not contain symlinks")
	}
	type policy struct{ path, data string }
	var pending []policy
	for _, name := range names {
		identityPath := filepath.Join(filepath.Dir(store), "identities")
		if _, err := VerifiedRecipientProtection(passage.Recipients[name], identityPath); err != nil {
			return fmt.Errorf("collection %q: %w", name, err)
		}
		dir := filepath.Join(store, name)
		resolved, err := resolvePath(dir)
		if err != nil {
			return err
		}
		if resolved != dir || !pathContains(root, resolved) {
			return fmt.Errorf("collection %q must stay within the store without symlinks", name)
		}
		path := filepath.Join(dir, ".age-recipients")
		data := strings.Join(passage.Recipients[name], "\n") + "\n"
		info, err := os.Lstat(path)
		if err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("policy %s must be a regular file", path)
			}
			old, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if string(old) != data {
				return fmt.Errorf("policy %s differs; explicit re-encryption/migration required before replacing it", path)
			}
			fmt.Fprintf(out, "unchanged %s\n", name)
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) && path == dir {
				return nil
			}
			if err != nil {
				return err
			}
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".age") {
				return fmt.Errorf("collection %q already contains encrypted entries; migrate explicitly before introducing a policy", name)
			}
			return nil
		}); err != nil {
			return err
		}
		pending = append(pending, policy{path, data})
		fmt.Fprintf(out, "create %s (future writes only)\n", name)
	}
	if !apply {
		return nil
	}
	for _, policy := range pending {
		child := exec.Command("age", "-R", "-")
		child.Env, err = ageEnvironment()
		if err != nil {
			return err
		}
		child.Stdin = strings.NewReader(policy.data)
		// age consumes recipients from stdin; an empty payload is supplied as a file.
		child.Args = append(child.Args, "/dev/null")
		child.Stdout = io.Discard
		var stderr bytes.Buffer
		child.Stderr = &stderr
		if err := child.Run(); err != nil {
			return fmt.Errorf("validate recipients: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
	}
	for _, policy := range pending {
		if err := os.MkdirAll(filepath.Dir(policy.path), 0700); err != nil {
			return err
		}
		if err := createPolicy(policy.path, []byte(policy.data)); err != nil {
			return err
		}
	}
	return nil
}

func createPolicy(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".recipients-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	// Link publishes the complete file atomically without replacing existing policy.
	if err := os.Link(file.Name(), path); err != nil {
		return fmt.Errorf("create policy %s: %w", path, err)
	}
	return nil
}
