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
	"go.yaml.in/yaml/v3"
	"golang.org/x/term"
)

func vaultHardwareInsertCommand(load func() (*config.Config, error)) *cobra.Command {
	var yubikey, stdin bool
	cmd := &cobra.Command{
		Use: "insert NAME --yubikey", Short: "Insert one YubiKey-protected secret", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yubikey {
				return fmt.Errorf("use passage insert %s for a normal secret, or add --yubikey", args[0])
			}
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
			if cfg.Vault.Passage == nil || len(cfg.Vault.Passage.YubiKeyRecipients) == 0 {
				return fmt.Errorf("no YubiKey registered; connect one and run wok vault yubikey add")
			}
			recipients := cfg.Vault.Passage.YubiKeyRecipients
			protection, err := VerifiedRecipientProtection(recipients, filepath.Join(mount, "identities"))
			if err != nil {
				return fmt.Errorf("YubiKey registration: %w", err)
			}
			if protection != "yubikey" {
				return fmt.Errorf("YubiKey recipients required; refusing software fallback")
			}
			store := filepath.Join(mount, "store")
			path, err := secretPath(store, args[0])
			if err != nil {
				return err
			}
			if err := requireNewSecret(path); err != nil {
				return err
			}
			var input io.Reader = cmd.InOrStdin()
			if !stdin {
				if !term.IsTerminal(int(os.Stdin.Fd())) {
					return fmt.Errorf("interactive terminal required; use --stdin to explicitly read a secret from stdin")
				}
				fmt.Fprint(cmd.ErrOrStderr(), "Password: ")
				value, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(cmd.ErrOrStderr())
				if err != nil {
					return fmt.Errorf("read password: %w", err)
				}
				defer clear(value)
				fmt.Fprint(cmd.ErrOrStderr(), "Confirm: ")
				confirmation, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(cmd.ErrOrStderr())
				if err != nil {
					return fmt.Errorf("read confirmation: %w", err)
				}
				defer clear(confirmation)
				if !bytes.Equal(value, confirmation) {
					return fmt.Errorf("passwords do not match")
				}
				value = append(value, '\n')
				defer clear(value)
				input = bytes.NewReader(value)
			}
			if err := encryptSecret(cmd.Context(), path, recipients, input, cmd.ErrOrStderr()); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Secret saved with YubiKey protection.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&yubikey, "yubikey", false, "encrypt to registered YubiKey recipients")
	cmd.Flags().BoolVar(&stdin, "stdin", false, "read the complete secret from stdin")
	return cmd
}

func encryptSecret(ctx context.Context, path string, recipients []string, input io.Reader, stderr io.Writer) error {
	if len(recipients) == 0 {
		return fmt.Errorf("no encryption recipient")
	}
	if err := requireNewSecret(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".wok-ciphertext-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	args := make([]string, 0, len(recipients)*2)
	for _, recipient := range recipients {
		args = append(args, "-r", recipient)
	}
	child := exec.CommandContext(ctx, "age", args...)
	child.Env, err = ageEnvironment()
	if err != nil {
		temp.Close()
		return err
	}
	child.Stdin, child.Stdout, child.Stderr = input, temp, stderr
	if err := child.Run(); err != nil {
		temp.Close()
		return fmt.Errorf("encrypt secret: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), path); err != nil {
		return fmt.Errorf("save secret without overwriting: %w", err)
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("secret saved, but directory sync failed: %w", err)
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("secret saved, but directory sync failed: %w", err)
	}
	return nil
}

func vaultYubiKeyCommand(load func() (*config.Config, error), dirs ...func() string) *cobra.Command {
	root := &cobra.Command{Use: "yubikey", Short: "Register an existing YubiKey"}
	var recipient, slot, serial string
	add := &cobra.Command{
		Use: "add [IDENTITY]", Short: "Verify and register an existing YubiKey", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && recipient != "" {
				return fmt.Errorf("--recipient requires an exported identity file")
			}
			if len(args) != 0 && (slot != "" || serial != "") {
				return fmt.Errorf("--slot and --serial are only for connected YubiKey discovery")
			}
			if len(args) != 0 && !isHybridYubiKeyRecipient(recipient) {
				return fmt.Errorf("an identity file requires --recipient with its hybrid PQ recipient")
			}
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
			if _, err := unlockedVault(cfg); err != nil {
				return err
			}
			var data []byte
			if len(args) == 0 {
				data, recipient, err = discoverYubiKey(cmd.Context(), slot, serial, cmd.ErrOrStderr())
			} else {
				data, err = os.ReadFile(args[0])
			}
			if err != nil {
				return err
			}
			defer clear(data)
			if err := validateYubiKeyIdentity(data); err != nil {
				return err
			}
			fmt.Fprintln(cmd.ErrOrStderr(), "Verifying YubiKey; enter your PIN and touch it if prompted.")
			if err := registerYubiKeyIdentity(cmd.Context(), filepath.Join(mount, "identities"), data, recipient); err != nil {
				return err
			}
			if len(dirs) == 0 {
				return fmt.Errorf("identity registered, but configuration directory unavailable; register it in Vault YAML")
			}
			if err := addYubiKeyRecipient(dirs[0](), cfg.Sources["Vault"], recipient); err != nil {
				return fmt.Errorf("identity verified, but configuration not saved; retry registration: %w", err)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "YubiKey verified and registered.")
			return nil
		},
	}
	add.Flags().StringVar(&recipient, "recipient", "", "hybrid PQ public recipient exported by age-plugin-yubikey")
	add.Flags().StringVar(&slot, "slot", "", "YubiKey slot when more than one identity exists")
	add.Flags().StringVar(&serial, "serial", "", "YubiKey serial when more than one device is connected")
	root.AddCommand(add)
	return root
}

func discoverYubiKey(ctx context.Context, slot, serial string, stderr io.Writer) ([]byte, string, error) {
	plugin, err := agePluginPath()
	if err != nil {
		return nil, "", fmt.Errorf("find age-plugin-yubikey: %w", err)
	}
	args := []string{"--identity"}
	if slot != "" {
		args = append(args, "--slot", slot)
	}
	if serial != "" {
		args = append(args, "--serial", serial)
	}
	child := exec.CommandContext(ctx, plugin, args...)
	child.Stdin = os.Stdin
	var warnings bytes.Buffer
	child.Stderr = &warnings
	data, err := child.Output()
	for _, line := range strings.Split(warnings.String(), "\n") {
		if line != "" && !strings.HasPrefix(line, "Recipient: ") {
			fmt.Fprintln(stderr, line)
		}
	}
	if err != nil {
		return nil, "", fmt.Errorf("read YubiKey identity: %w", err)
	}
	var recipients []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "#"))
			if value, ok := strings.CutPrefix(line, "Recipient:"); ok {
				recipients = append(recipients, strings.TrimSpace(value))
			}
		}
	}
	if len(recipients) == 0 {
		clear(data)
		return nil, "", fmt.Errorf("no age identity found; connect a provisioned YubiKey or create an identity with age-plugin-yubikey --generate")
	}
	if len(recipients) > 1 {
		clear(data)
		return nil, "", fmt.Errorf("found %d YubiKey recipients; connect one key or specify --slot and --serial", len(recipients))
	}
	if !isHybridYubiKeyRecipient(recipients[0]) {
		clear(data)
		return nil, "", fmt.Errorf("YubiKey identity is not hybrid PQ (age1tagpq1); use a provisioned hybrid identity")
	}
	if err := validateYubiKeyIdentity(data); err != nil {
		clear(data)
		return nil, "", err
	}
	return data, recipients[0], nil
}

func addYubiKeyRecipient(dir, path, recipient string) error {
	return addVaultRecipient(dir, path, recipient, true)
}

func addVaultRecipient(dir, path, recipient string, hardware bool) error {
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(original))
	var documents []*yaml.Node
	found := false
	for {
		var doc yaml.Node
		if err := decoder.Decode(&doc); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		if len(doc.Content) == 0 {
			continue
		}
		root := doc.Content[0]
		if yamlField(root, "kind") != nil && yamlField(root, "kind").Value == "Vault" {
			spec := yamlField(root, "spec")
			passage, err := yamlMapping(spec, "passage")
			if err != nil {
				return err
			}
			parent, key := passage, "yubikeyRecipients"
			if !hardware {
				parent, err = yamlMapping(passage, "recipients")
				if err != nil {
					return err
				}
				key = "."
			}
			list := yamlField(parent, key)
			if list == nil {
				list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
				parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, list)
			}
			if list.Kind != yaml.SequenceNode {
				return fmt.Errorf("%s must be a list", key)
			}
			for _, entry := range list.Content {
				if entry.Value == recipient {
					return nil
				}
			}
			if !hardware && len(list.Content) > 0 {
				return fmt.Errorf("default recipient is already configured; refusing replacement")
			}
			list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: recipient})
			found = true
		}
		documents = append(documents, &doc)
	}
	if !found {
		return fmt.Errorf("Vault resource not found")
	}
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	for _, doc := range documents {
		if err := encoder.Encode(doc); err != nil {
			return err
		}
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	snapshot, cleanup, err := configurationCopy(dir)
	if err != nil {
		return err
	}
	defer cleanup()
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return fmt.Errorf("Vault file is outside configuration directory")
	}
	if err := os.WriteFile(filepath.Join(snapshot, rel), output.Bytes(), 0600); err != nil {
		return err
	}
	if _, err := config.Load(snapshot); err != nil {
		return err
	}
	return saveResource(path, original, output.Bytes())
}

func yamlMapping(parent *yaml.Node, name string) (*yaml.Node, error) {
	if parent == nil || parent.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s parent must be a mapping", name)
	}
	field := yamlField(parent, name)
	if field == nil {
		field = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, field)
	}
	if field.Tag == "!!null" {
		field.Kind, field.Tag, field.Value = yaml.MappingNode, "!!map", ""
	}
	if field.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s must be a mapping", name)
	}
	return field, nil
}

func yamlField(node *yaml.Node, name string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i+1]
		}
	}
	return nil
}
