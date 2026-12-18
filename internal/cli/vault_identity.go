package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Breee/system-setup/internal/config"
	"github.com/spf13/cobra"
)

func vaultIdentityCommand(load func() (*config.Config, error)) *cobra.Command {
	root := &cobra.Command{Use: "identity", Short: "Create a software key or register an existing YubiKey identity"}
	root.AddCommand(&cobra.Command{
		Use: "create", Short: "Add a new software age identity; print only its public recipient", Args: cobra.NoArgs,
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
			recipient, err := createSoftwareIdentity(cmd.Context(), filepath.Join(mount, "identities"))
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), recipient)
			fmt.Fprintln(cmd.ErrOrStderr(), "Software identity saved. Add this public recipient to your Vault collection configuration, then run vault policy apply.")
			return nil
		},
	})
	var recipient string
	register := &cobra.Command{
		Use:   "register-yubikey FILE --recipient RECIPIENT",
		Short: "Verify and register an exported identity (requires the existing YubiKey, may prompt for PIN/touch)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isHybridYubiKeyRecipient(recipient) && !strings.HasPrefix(recipient, "age1yubikey") {
				return fmt.Errorf("--recipient must be a YubiKey age recipient")
			}
			if strings.HasPrefix(recipient, "age1yubikey") && !isHybridYubiKeyRecipient(recipient) {
				return fmt.Errorf("--recipient is legacy YubiKey protection; only age1tagpq1 hybrid PQ recipients are accepted for new registration")
			}
			cfg, err := load()
			if err != nil {
				return err
			}
			mount, err := unlockedVault(cfg)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			defer clear(data)
			if err := validateYubiKeyIdentity(data); err != nil {
				return err
			}
			release, err := lockVault(mount)
			if err != nil {
				return err
			}
			defer release()
			if err := registerYubiKeyIdentity(cmd.Context(), filepath.Join(mount, "identities"), data, recipient); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), recipient)
			fmt.Fprintln(cmd.ErrOrStderr(), "YubiKey identity verified and registered; existing keys preserved. Add only hardware recipients to hardware-required collections.")
			return nil
		},
	}
	register.Flags().StringVar(&recipient, "recipient", "", "public recipient exported by age-plugin-yubikey")
	_ = register.MarkFlagRequired("recipient")
	root.AddCommand(register)
	return root
}

func createSoftwareIdentity(ctx context.Context, path string) (string, error) {
	// Refuse repeat setup rather than silently accumulating software keys.
	old, err := readIdentityFile(path)
	if err != nil {
		return "", err
	}
	defer clear(old)
	for _, line := range strings.Split(string(old), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "AGE-SECRET-KEY-") {
			return "", fmt.Errorf("a software identity already exists; preserve it and use its public recipient")
		}
	}
	generate := exec.CommandContext(ctx, "age-keygen")
	key, err := generate.Output()
	if err != nil {
		return "", fmt.Errorf("generate software identity: %w", err)
	}
	defer clear(key)
	if !containsNativePQSecret(key) {
		return "", fmt.Errorf("age-keygen did not generate a native post-quantum identity")
	}
	public := exec.CommandContext(ctx, "age-keygen", "-y")
	public.Stdin = bytes.NewReader(key)
	output, err := public.Output()
	if err != nil {
		return "", fmt.Errorf("derive public recipient: %w", err)
	}
	recipient := strings.TrimSpace(string(output))
	if !strings.HasPrefix(recipient, "age1pq1") || strings.ContainsAny(recipient, " \t\r\n") {
		return "", fmt.Errorf("age-keygen did not return an age1pq1 native post-quantum recipient")
	}
	if err := appendIdentity(path, old, key); err != nil {
		return "", err
	}
	return recipient, nil
}

func readIdentityFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("existing identities must be a regular, private file (0600); refusing to replace it")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "AGE-SECRET-KEY-") && !strings.HasPrefix(line, "AGE-PLUGIN-") {
			return nil, fmt.Errorf("existing identities are not a supported plaintext age identity list; migrate manually without overwriting it")
		}
	}
	return data, nil
}

func validateYubiKeyIdentity(data []byte) error {
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "AGE-PLUGIN-YUBIKEY-") || strings.ContainsAny(line, " \t\r") {
			return fmt.Errorf("export must contain only one YubiKey plugin identity, not software private keys")
		}
		count++
	}
	if count != 1 {
		return fmt.Errorf("export must contain exactly one YubiKey plugin identity")
	}
	return nil
}

// RecipientKind provides syntactic recipient classification for vault setup and TUI details.
// It deliberately does not claim that a tagpq recipient belongs to a YubiKey.
func RecipientKind(recipient string) string {
	switch {
	case strings.HasPrefix(recipient, "age1pq1"):
		return "native-software-pq"
	case strings.HasPrefix(recipient, "age1tagpq1"):
		return "hybrid-yubikey-pq-candidate"
	case strings.HasPrefix(recipient, "age1yubikey"):
		return "legacy-yubikey"
	case strings.HasPrefix(recipient, "age1"):
		return "legacy"
	default:
		return "unknown"
	}
}

// VerifiedRecipientProtection requires an association recorded only after the
// challenge in registerYubiKeyIdentity succeeds. This is safe to call from setup and TUI code.
func VerifiedRecipientProtection(recipients []string, identityPath string) (string, error) {
	if len(recipients) == 0 {
		return "", fmt.Errorf("no recipients declared")
	}
	protection := ""
	var data []byte
	var err error
	for _, recipient := range recipients {
		if strings.HasPrefix(recipient, "age1tagpq1") {
			data, err = readIdentityFile(identityPath)
			if err != nil {
				return "", err
			}
			defer clear(data)
			break
		}
	}
	for _, recipient := range recipients {
		kind := RecipientKind(recipient)
		var next string
		switch kind {
		case "native-software-pq":
			next = "software"
		case "hybrid-yubikey-pq-candidate":
			if !containsVerifiedYubiKeyAssociation(data, recipient) {
				return "", fmt.Errorf("hybrid PQ recipient %q has no challenge-proven YubiKey association", recipient)
			}
			next = "yubikey"
		case "legacy-yubikey", "legacy":
			return "", fmt.Errorf("legacy non-PQ recipient %q is not accepted for new encryption", recipient)
		default:
			return "", fmt.Errorf("unsupported recipient %q", recipient)
		}
		if protection != "" && protection != next {
			return "", fmt.Errorf("recipients mix software and YubiKey protection")
		}
		protection = next
	}
	return protection, nil
}

// SoftwarePublicRecipient returns one native age1pq1 recipient from an identity file.
// It derives it without prompting or copying private key material to an output file.
func SoftwarePublicRecipient(ctx context.Context, identityPath string) (string, error) {
	data, err := readIdentityFile(identityPath)
	if err != nil {
		return "", err
	}
	defer clear(data)
	var native []byte
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "AGE-SECRET-KEY-PQ-") {
			native = append(native, line...)
			native = append(native, '\n')
			count++
		}
	}
	if count != 1 {
		return "", fmt.Errorf("identity file must contain exactly one native post-quantum software identity")
	}
	defer clear(native)
	public := exec.CommandContext(ctx, "age-keygen", "-y")
	public.Stdin = bytes.NewReader(native)
	output, err := public.Output()
	if err != nil {
		return "", fmt.Errorf("derive public software recipient: %w", err)
	}
	recipient := strings.TrimSpace(string(output))
	if !strings.HasPrefix(recipient, "age1pq1") || strings.ContainsAny(recipient, " \t\r\n") {
		return "", fmt.Errorf("age-keygen did not return an age1pq1 native post-quantum recipient")
	}
	return recipient, nil
}

func containsNativePQSecret(data []byte) bool {
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "AGE-SECRET-KEY-PQ-") {
			count++
		}
	}
	return count == 1
}

func containsVerifiedYubiKeyAssociation(data []byte, recipient string) bool {
	marker := "# verified YubiKey recipient: " + recipient
	plugin := false
	marked := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "AGE-PLUGIN-YUBIKEY-") {
			plugin = true
		}
		if line == marker {
			marked = true
		}
	}
	return plugin && marked
}

func isHybridYubiKeyRecipient(recipient string) bool {
	return strings.HasPrefix(recipient, "age1tagpq1") && !strings.ContainsAny(recipient, " \t\r\n")
}

func registerYubiKeyIdentity(ctx context.Context, path string, identity []byte, recipient string) error {
	if !isHybridYubiKeyRecipient(recipient) {
		return fmt.Errorf("only age1tagpq1 hybrid PQ YubiKey recipients are accepted for new registration")
	}
	old, err := readIdentityFile(path)
	if err != nil {
		return err
	}
	defer clear(old)
	temp, err := os.CreateTemp(filepath.Dir(path), ".identity-check-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(identity); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	var challenge [32]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return err
	}
	encrypt := exec.CommandContext(ctx, "age", "-r", recipient)
	env, err := ageEnvironment()
	if err != nil {
		return err
	}
	encrypt.Env = env
	encrypt.Stdin = bytes.NewReader(challenge[:])
	encrypt.Stderr = os.Stderr
	ciphertext, err := encrypt.Output()
	if err != nil {
		return fmt.Errorf("validate YubiKey recipient: %w", err)
	}
	decrypt := exec.CommandContext(ctx, "age", "-d", "-i", temp.Name())
	decrypt.Env = env
	decrypt.Stdin = bytes.NewReader(ciphertext)
	decrypt.Stderr = os.Stderr
	plaintext, err := decrypt.Output()
	if err != nil {
		return fmt.Errorf("verify YubiKey identity (device/PIN/touch required): %w", err)
	}
	if !bytes.Equal(plaintext, challenge[:]) {
		return fmt.Errorf("YubiKey identity did not decrypt the verification challenge")
	}
	var additions []string
	for _, line := range strings.Split(string(identity), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "AGE-PLUGIN-YUBIKEY-") {
			if !containsIdentity(old, line) {
				additions = append(additions, line)
			}
		}
	}
	marker := []byte("# verified YubiKey recipient: " + recipient + "\n")
	if containsVerifiedYubiKeyAssociation(old, recipient) {
		return nil
	}
	return appendIdentity(path, old, append(marker, append([]byte(strings.Join(additions, "\n")), '\n')...))
}

func containsIdentity(data []byte, identity string) bool {
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == identity {
			return true
		}
	}
	return false
}

func appendIdentity(path string, old, addition []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".identities-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	data := append(bytes.TrimRight(old, "\n"), '\n')
	if len(old) == 0 {
		data = nil
	}
	data = append(data, addition...)
	defer clear(data)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if len(old) == 0 {
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("identity file appeared during setup; refusing to overwrite it")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Link(temp.Name(), path); err != nil {
			return err
		}
	} else if err := os.Rename(temp.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("identity written but directory durability check failed: %w", err)
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("identity written but directory sync failed; check file before retrying: %w", err)
	}
	return nil
}
