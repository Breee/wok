package cli

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Breee/system-setup/internal/config"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func vaultCommand(load func() (*config.Config, error), configDir ...func() string) *cobra.Command {
	root := &cobra.Command{Use: "vault", Short: "Manage the gocryptfs vault"}
	for _, action := range []string{"status", "init", "unlock", "ensure", "lock"} {
		action := action
		root.AddCommand(&cobra.Command{
			Use: action, Short: action + " vault", Hidden: action == "ensure", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				cfg, err := load()
				if err != nil {
					return err
				}
				if cfg.Vault == nil {
					return fmt.Errorf("no Vault resource configured")
				}
				encrypted, err := config.ExpandHome(cfg.Vault.EncryptedDir)
				if err != nil {
					return err
				}
				mount, err := config.ExpandHome(cfg.Vault.MountDir)
				if err != nil {
					return err
				}
				encrypted, mount, err = resolveVaultPaths(encrypted, mount)
				if err != nil {
					return err
				}
				if action != "status" {
					release, err := lockVault(mount)
					if err != nil {
						return err
					}
					defer release()
				}
				fsType, err := mountedType(mount)
				if err != nil {
					return err
				}
				if fsType != "" && fsType != "fuse.gocryptfs" {
					return fmt.Errorf("%s is mounted with unexpected filesystem %s", mount, fsType)
				}
				switch action {
				case "init":
					if fsType != "" {
						return fmt.Errorf("refusing to initialize an already mounted vault")
					}
					if !term.IsTerminal(int(os.Stdin.Fd())) {
						return fmt.Errorf("vault init requires an interactive terminal for password setup; passwords must not be passed as arguments")
					}
					if len(configDir) == 0 || cfg.Sources["Vault"] == "" {
						return fmt.Errorf("Vault configuration path is required for setup")
					}
					if cfg.Vault.Passage != nil && len(cfg.Vault.Passage.Recipients["."]) > 0 {
						return fmt.Errorf("default recipient is already configured; refusing to replace it")
					}
					if err := initializeVault(encrypted, mount, runInteractive); err != nil {
						return err
					}
					if err := runInteractive("gocryptfs", encrypted, mount); err != nil {
						return fmt.Errorf("vault initialized but unlock failed; run wok vault unlock: %w", err)
					}
					kind, err := mountedType(mount)
					if err != nil {
						return err
					}
					if kind != "fuse.gocryptfs" {
						return fmt.Errorf("vault initialized but not mounted at %s", mount)
					}
					if err := finishVaultSetup(cmd.Context(), configDir[0](), cfg.Sources["Vault"], mount, cmd.OutOrStdout()); err != nil {
						return err
					}
					fmt.Fprintln(cmd.OutOrStdout(), "Vault ready. Back up the encrypted directory and recovery information securely.")
					return nil
				case "status":
					if fsType == "" {
						fmt.Fprintln(cmd.OutOrStdout(), "locked")
					} else {
						fmt.Fprintln(cmd.OutOrStdout(), "unlocked")
					}
				case "unlock", "ensure":
					if fsType != "" {
						if action == "ensure" {
							return nil
						}
						return fmt.Errorf("%s is already mounted; verify its source before using it", mount)
					}
					if action == "ensure" && !term.IsTerminal(int(os.Stdin.Fd())) {
						return fmt.Errorf("vault is locked; open an interactive terminal to unlock it")
					}
					if _, err := os.Stat(filepath.Join(encrypted, "gocryptfs.conf")); err != nil {
						return fmt.Errorf("existing gocryptfs configuration: %w", err)
					}
					if err := os.MkdirAll(mount, 0700); err != nil {
						return err
					}
					entries, err := os.ReadDir(mount)
					if err != nil {
						return err
					}
					if len(entries) != 0 {
						return fmt.Errorf("refusing to mount over non-empty directory %s", mount)
					}
					if err := runInteractive("gocryptfs", encrypted, mount); err != nil {
						return err
					}
					kind, err := mountedType(mount)
					if err != nil {
						return err
					}
					if kind != "fuse.gocryptfs" {
						return fmt.Errorf("gocryptfs exited but vault is not mounted at %s", mount)
					}
					return nil
				case "lock":
					if fsType == "" {
						return fmt.Errorf("%s is not mounted", mount)
					}
					if err := runInteractive("fusermount3", "-u", mount); err != nil {
						return err
					}
					kind, err := mountedType(mount)
					if err != nil {
						return err
					}
					if kind != "" {
						return fmt.Errorf("unmount exited but %s is still mounted", mount)
					}
					return nil
				}
				return nil
			},
		})
	}
	policy, identity, secret := vaultPolicyCommand(load), vaultIdentityCommand(load), vaultSecretCommand(load)
	policy.Hidden, identity.Hidden, secret.Hidden = true, true, true
	root.AddCommand(policy, vaultPassageCommand(load), vaultTUICommand(load, configDir...), vaultDoctorCommand(load), identity, secret, vaultListCommand(load), vaultHardwareInsertCommand(load), vaultYubiKeyCommand(load, configDir...))
	return root
}

func finishVaultSetup(ctx context.Context, dir, vaultFile, mount string, out io.Writer) error {
	recipient, err := createSoftwareIdentity(ctx, filepath.Join(mount, "identities"))
	if err != nil {
		return fmt.Errorf("vault initialized and unlocked; identity setup failed: %w", err)
	}
	if err := addVaultRecipient(dir, vaultFile, recipient, false); err != nil {
		return fmt.Errorf("vault initialized and identity saved, but YAML update failed: %w", err)
	}
	passage := &config.Passage{Recipients: map[string][]string{".": {recipient}}}
	if err := reconcilePolicies(filepath.Join(mount, "store"), passage, true, out); err != nil {
		return fmt.Errorf("vault initialized and identity saved; run wok vault policy apply to finish setup: %w", err)
	}
	return nil
}

func initializeVault(encrypted, mount string, run func(string, ...string) error) error {
	for _, dir := range []string{encrypted, mount} {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("initialization requires private directories (0700), not files or symlinks: %s", dir)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			return fmt.Errorf("refusing to initialize non-empty directory %s; existing data is never replaced", dir)
		}
	}
	for _, dir := range []string{encrypted, mount} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	if err := run("gocryptfs", "-init", encrypted); err != nil {
		return fmt.Errorf("initialize gocryptfs: %w; inspect directories before retrying", err)
	}
	if err := regularVaultFile(filepath.Join(encrypted, "gocryptfs.conf"), false); err != nil {
		return fmt.Errorf("gocryptfs exited but initialization could not be verified: %w", err)
	}
	return nil
}

func lockVault(mount string) (func(), error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(cache, "system-setup")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, fmt.Sprintf("vault-%x.lock", sha256.Sum256([]byte(mount))))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, err
	}
	return func() { file.Close() }, nil
}

func resolveVaultPaths(encrypted, mount string) (string, string, error) {
	encrypted, err := resolvePath(encrypted)
	if err != nil {
		return "", "", fmt.Errorf("resolve encrypted vault directory: %w", err)
	}
	mount, err = resolvePath(mount)
	if err != nil {
		return "", "", fmt.Errorf("resolve vault mount directory: %w", err)
	}
	if pathContains(encrypted, mount) || pathContains(mount, encrypted) {
		return "", "", fmt.Errorf("vault directories must be distinct and non-overlapping")
	}
	return encrypted, mount, nil
}

func resolvePath(path string) (string, error) {
	current, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	current = filepath.Clean(current)
	var missing []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if _, lstatErr := os.Lstat(current); lstatErr == nil || !os.IsNotExist(lstatErr) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}

func pathContains(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	return err == nil && (relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))))
}

func mountedType(path string) (string, error) {
	file, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return "", err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 7 {
			continue
		}
		mount := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(fields[4])
		if mount != path {
			continue
		}
		for i := 6; i+1 < len(fields); i++ {
			if fields[i] == "-" {
				return fields[i+1], nil
			}
		}
		return "", fmt.Errorf("invalid mountinfo entry for %s", path)
	}
	return "", scanner.Err()
}
