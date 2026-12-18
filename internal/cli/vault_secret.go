package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Breee/system-setup/internal/config"
	"github.com/spf13/cobra"
)

func vaultSecretCommand(load func() (*config.Config, error)) *cobra.Command {
	root := &cobra.Command{Use: "secret", Short: "Use declared software or YubiKey collections without recipient overrides"}
	for _, action := range []string{"insert", "show", "migrate"} {
		var collection, protection string
		var stdin, removeSource bool
		use, nargs := action+" NAME", 1
		if action == "migrate" {
			use, nargs = "migrate SOURCE NAME", 2
		}
		cmd := &cobra.Command{
			Use: use, Short: action + " a secret", Args: cobra.ExactArgs(nargs),
			RunE: func(cmd *cobra.Command, args []string) error {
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
				name := args[len(args)-1]
				entry, path, err := collectionEntry(cfg.Vault.Passage, mount, collection, protection, name)
				if err != nil {
					return err
				}
				switch action {
				case "show":
					if err := requireRegularSecret(path); err != nil {
						return err
					}
					return passageRun(cmd.Context(), mount, []string{"show", entry}, os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr())
				case "insert":
					if err := requireNewSecret(path); err != nil {
						return err
					}
					args := []string{"insert"}
					if stdin {
						args = append(args, "-m")
					}
					args = append(args, entry)
					return passageRun(cmd.Context(), mount, args, os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr())
				case "migrate":
					source, err := secretPath(filepath.Join(mount, "store"), args[0])
					if err != nil {
						return err
					}
					return migrateSecret(cmd.Context(), mount, args[0], source, entry, path, removeSource, cmd.ErrOrStderr())
				}
				return fmt.Errorf("unsupported secret operation")
			},
		}
		cmd.Flags().StringVar(&collection, "collection", ".", "declared destination collection")
		cmd.Flags().StringVar(&protection, "protection", "auto", "recipient type: auto, software, or yubikey")
		if action == "insert" {
			cmd.Flags().BoolVar(&stdin, "stdin", false, "read the complete secret from stdin instead of Passage's hidden prompt")
		}
		if action == "migrate" {
			cmd.Flags().BoolVar(&removeSource, "remove-source", false, "remove original ciphertext only after verified destination decryption; backups/history remain")
		}
		root.AddCommand(cmd)
	}
	return root
}

func passageRun(ctx context.Context, mount string, args []string, input io.Reader, output, stderr io.Writer) error {
	return passageRunPQC(ctx, mount, args, input, output, stderr, "")
}

func passageRunPQC(ctx context.Context, mount string, args []string, input io.Reader, output, stderr io.Writer, pqcRequired string) error {
	child := exec.CommandContext(ctx, "passage", args...)
	var err error
	child.Env, err = passageEnvPQC(mount, pqcRequired)
	if err != nil {
		return err
	}
	identityPath, err := passageIdentities(ctx, mount, args, stderr)
	if err != nil {
		return err
	}
	if identityPath != "" {
		defer os.Remove(identityPath)
		child.Env = replaceEnv(child.Env, "PASSAGE_IDENTITIES_FILE", identityPath)
	}
	child.Stdin, child.Stdout, child.Stderr = input, output, stderr
	if err := child.Run(); err != nil {
		return fmt.Errorf("passage operation failed: %w", err)
	}
	return nil
}

func collectionEntry(passage *config.Passage, mount, collection, protection, name string) (string, string, error) {
	if protection != "auto" && protection != "software" && protection != "yubikey" {
		return "", "", fmt.Errorf("--protection must be auto, software, or yubikey")
	}
	if passage == nil || len(passage.Recipients[collection]) == 0 {
		return "", "", fmt.Errorf("collection %q has no declared recipient policy", collection)
	}
	recipients := passage.Recipients[collection]
	if protection == "auto" {
		protection = RecipientProtection(recipients)
		if protection == "" {
			return "", "", fmt.Errorf("collection %q has unsupported or mixed recipients", collection)
		}
	}
	if RecipientProtection(recipients) != protection {
		return "", "", fmt.Errorf("collection %q contains recipients inconsistent with required %s protection", collection, protection)
	}
	if err := validSecretName(name); err != nil {
		return "", "", err
	}
	if collection != "." {
		if err := validSecretName(collection); err != nil {
			return "", "", err
		}
	}
	entry := filepath.Join(collection, name)
	store := filepath.Join(mount, "store")
	path, err := secretPath(store, entry)
	if err != nil {
		return "", "", err
	}
	expected := strings.Join(recipients, "\n") + "\n"
	policyDir := filepath.Join(store, collection)
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		policy := filepath.Join(dir, ".age-recipients")
		info, err := os.Lstat(policy)
		if err == nil {
			if dir != policyDir || !info.Mode().IsRegular() {
				return "", "", fmt.Errorf("entry has an unexpected nested or symlinked recipient policy")
			}
			data, err := os.ReadFile(policy)
			if err != nil {
				return "", "", err
			}
			if string(data) != expected {
				return "", "", fmt.Errorf("recipient policy differs from declaration; review vault policy plan")
			}
			break
		}
		if !os.IsNotExist(err) {
			return "", "", err
		}
		if dir == policyDir || dir == store {
			return "", "", fmt.Errorf("collection policy is not applied; run vault policy apply first")
		}
	}
	if _, err := VerifiedRecipientProtection(recipients, filepath.Join(mount, "identities")); err != nil {
		return "", "", err
	}
	return entry, path, nil
}

func RecipientProtection(recipients []string) string {
	protection := ""
	for _, recipient := range recipients {
		switch RecipientKind(recipient) {
		case "native-software-pq":
			if protection != "" && protection != "software" {
				return ""
			}
			protection = "software"
		case "hybrid-yubikey-pq-candidate":
			if protection != "" && protection != "yubikey" {
				return ""
			}
			protection = "yubikey"
		default:
			return ""
		}
	}
	return protection
}

// recipientProtection keeps the existing shared TUI call site compatible.
func recipientProtection(recipients []string) string {
	return RecipientProtection(recipients)
}

func validSecretName(name string) error {
	if name == "" || filepath.IsAbs(name) || filepath.Clean(name) != name || strings.ContainsAny(name, "\\\x00\r\n") {
		return fmt.Errorf("secret names must be clean relative paths")
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "-") {
			return fmt.Errorf("secret path components must not start with . or -")
		}
	}
	return nil
}

func secretPath(store, entry string) (string, error) {
	if err := validSecretName(entry); err != nil {
		return "", err
	}
	path := filepath.Join(store, entry+".age")
	resolved, err := resolvePath(path)
	if err != nil {
		return "", err
	}
	if resolved != path || !pathContains(store, path) {
		return "", fmt.Errorf("secret paths must remain inside the store without symlinks")
	}
	return path, nil
}

func requireNewSecret(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("destination secret already exists; refusing to overwrite it")
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func requireRegularSecret(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("secret must be a regular ciphertext file")
	}
	return nil
}

func migrateSecret(ctx context.Context, mount, sourceEntry, sourcePath, targetEntry, targetPath string, removeSource bool, stderr io.Writer) error {
	if err := requireNewSecret(targetPath); err != nil {
		return err
	}
	if err := requireRegularSecret(sourcePath); err != nil {
		return err
	}
	sourceCiphertext, err := os.ReadFile(sourcePath)
	if err != nil {
		return err
	}
	var plain bytes.Buffer
	if err := passageRunPQC(ctx, mount, []string{"show", sourceEntry}, os.Stdin, &plain, stderr, "ALLOW_ONLY_DECRYPT"); err != nil {
		clear(plain.Bytes())
		return fmt.Errorf("read source; no migration performed: %w", err)
	}
	defer clear(plain.Bytes())
	if err := passageRun(ctx, mount, []string{"insert", "-m", targetEntry}, bytes.NewReader(plain.Bytes()), io.Discard, stderr); err != nil {
		return fmt.Errorf("write destination; source retained, inspect destination before retrying: %w", err)
	}
	var verified bytes.Buffer
	defer func() { clear(verified.Bytes()) }()
	if err := passageRun(ctx, mount, []string{"show", targetEntry}, os.Stdin, &verified, stderr); err != nil {
		return fmt.Errorf("destination verification failed; source retained, inspect destination before retrying: %w", err)
	}
	if !bytes.Equal(plain.Bytes(), verified.Bytes()) {
		return fmt.Errorf("destination plaintext differs; source retained, inspect destination before retrying")
	}
	if removeSource {
		current, err := os.ReadFile(sourcePath)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, sourceCiphertext) {
			return fmt.Errorf("source changed during migration; both copies retained")
		}
		if err := os.Remove(sourcePath); err != nil {
			return fmt.Errorf("destination verified but source removal failed: %w", err)
		}
		fmt.Fprintln(stderr, "Destination verified; original file removed. Backups and Git history may still allow the old protection.")
	} else {
		fmt.Fprintln(stderr, "Destination verified; original retained. Its previous recipients still have access to the original.")
	}
	return nil
}
