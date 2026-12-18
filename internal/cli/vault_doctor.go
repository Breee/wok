package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Breee/system-setup/internal/config"
	"github.com/spf13/cobra"
)

func vaultDoctorCommand(load func() (*config.Config, error)) *cobra.Command {
	return &cobra.Command{
		Use: "doctor", Short: "Check prerequisites without unlocking or reading secrets", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := load()
			if err != nil {
				return err
			}
			return vaultDoctor(cfg, cmd.OutOrStdout())
		},
	}
}

func vaultDoctor(cfg *config.Config, out io.Writer) error {
	if cfg.Vault == nil {
		return fmt.Errorf("no Vault resource configured")
	}
	failures := 0
	check := func(label string, err error) {
		if err != nil {
			failures++
			fmt.Fprintf(out, "FAIL %s: %v\n", label, err)
		} else {
			fmt.Fprintf(out, "OK   %s\n", label)
		}
	}
	tools := []string{"gocryptfs", "fusermount3", "age", "age-keygen", "passage"}
	hasYubiKey := false
	policies := cfg.Vault.Passage
	if policies != nil {
		hasYubiKey = len(policies.YubiKeyRecipients) > 0
		for _, recipients := range policies.Recipients {
			for _, recipient := range recipients {
				if strings.HasPrefix(recipient, "age1tagpq1") {
					hasYubiKey = true
				}
			}
		}
	}
	if hasYubiKey {
		tools = append(tools, "age-plugin-yubikey")
	}
	for _, tool := range tools {
		_, err := exec.LookPath(tool)
		if tool == "age-plugin-yubikey" {
			_, err = agePluginPath()
		}
		check("installed "+tool, err)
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
	check("existing gocryptfs configuration", regularVaultFile(filepath.Join(encrypted, "gocryptfs.conf"), false))
	kind, err := mountedType(mount)
	if err != nil {
		check("mount status", err)
	} else if kind == "" {
		fmt.Fprintln(out, "INFO vault locked; identities and store checks deferred until unlocked")
	} else if kind != "fuse.gocryptfs" {
		check("mount filesystem", fmt.Errorf("unexpected filesystem %q", kind))
	} else {
		fmt.Fprintln(out, "OK   vault mounted (verify encrypted source independently)")
		identityPath := filepath.Join(mount, "identities")
		check("Passage identities file", regularVaultFile(identityPath, true))
		if hasYubiKey {
			doctorYubiKeyAssociations(out, policies, identityPath)
		}
		info, err := os.Lstat(filepath.Join(mount, "store"))
		if err == nil && !info.IsDir() {
			err = fmt.Errorf("store must be a directory, not a symlink or file")
		}
		check("Passage store directory", err)
	}
	if policies == nil || len(policies.Recipients) == 0 {
		fmt.Fprintln(out, "WARN no recipient policies declared; configure Vault.spec.passage.recipients for selected collections")
	} else {
		fmt.Fprintln(out, "INFO default recipient configured")
	}
	if hasYubiKey {
		fmt.Fprintln(out, "INFO YubiKey recipients declared; device presence, identity matching, PIN/touch policy, and decryption are not tested")
		doctorMixedRecipients(out, policies)
	}
	fmt.Fprintln(out, "INFO no secrets read, no commands executed, no tools installed")
	if failures != 0 {
		return fmt.Errorf("vault doctor found %d prerequisite problem(s); install missing tools or correct the reported paths", failures)
	}
	return nil
}

func doctorYubiKeyAssociations(out io.Writer, policies *config.Passage, identityPath string) {
	hardware := append([]string(nil), policies.YubiKeyRecipients...)
	for _, recipients := range policies.Recipients {
		for _, recipient := range recipients {
			if isHybridYubiKeyRecipient(recipient) {
				hardware = append(hardware, recipient)
			}
		}
	}
	if protection, err := VerifiedRecipientProtection(hardware, identityPath); err == nil && protection == "yubikey" {
		fmt.Fprintln(out, "OK   hybrid PQ YubiKey recipients have challenge-proven registered associations")
	} else {
		fmt.Fprintln(out, "WARN one or more hybrid PQ YubiKey recipients lack challenge-proven associations in the identities file")
	}
}

func doctorMixedRecipients(out io.Writer, policies *config.Passage) {
	for _, recipients := range policies.Recipients {
		hardware, software := false, false
		for _, recipient := range recipients {
			hardware = hardware || isHybridYubiKeyRecipient(recipient)
			software = software || (strings.HasPrefix(recipient, "age1") && !isHybridYubiKeyRecipient(recipient))
		}
		if hardware && software {
			fmt.Fprintln(out, "WARN a recipient policy mixes YubiKey and non-YubiKey recipients, allowing decryption without a YubiKey")
			return
		}
	}
}

func regularVaultFile(path string, private bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file, not a symlink", path)
	}
	if info.Size() == 0 {
		return fmt.Errorf("%s is empty", path)
	}
	if private && info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("%s must not be accessible to group or others; restrict its permissions to 0600", path)
	}
	return nil
}
