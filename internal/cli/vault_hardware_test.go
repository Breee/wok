package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/system-setup/internal/config"
)

func TestEncryptSecretPassageCompatibleAndNoOverwrite(t *testing.T) {
	for _, name := range []string{"age", "age-keygen", "passage"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " not installed")
		}
	}
	mount := t.TempDir()
	ctx := context.Background()
	recipient, err := createSoftwareIdentity(ctx, filepath.Join(mount, "identities"))
	if err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(mount, "store")
	path, err := secretPath(store, "nested/example")
	if err != nil {
		t.Fatal(err)
	}
	secret := "disposable example\nsecond line\n"
	if err := encryptSecret(ctx, path, []string{recipient}, strings.NewReader(secret), io.Discard); err != nil {
		t.Fatal(err)
	}
	ciphertext, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, []byte(secret)) {
		t.Fatal("plaintext in ciphertext")
	}
	var output bytes.Buffer
	if err := passageRun(ctx, mount, []string{"show", "nested/example"}, nil, &output, io.Discard); err != nil {
		t.Fatal(err)
	}
	if output.String() != secret {
		t.Fatal("Passage did not recover exact input")
	}
	if err := encryptSecret(ctx, path, []string{recipient}, strings.NewReader("replacement"), io.Discard); err == nil {
		t.Fatal("must not overwrite an existing secret")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, ciphertext) {
		t.Fatal("existing ciphertext changed")
	}
}

func TestYubiKeyRegistrationUpdatesOnlyPublicConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vault.yaml")
	yml := "apiVersion: " + config.Version + "\nkind: Vault\nmetadata: {name: test}\nspec:\n  encryptedDir: /tmp/wok-test-encrypted\n  mountDir: /tmp/wok-test-mount\n  passage:\n    shellIntegration: true\n    recipients: {'.': [age1pq1software]}\n"
	if err := os.WriteFile(path, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := addYubiKeyRecipient(dir, path, "age1tagpq1example"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Vault.Passage.ShellIntegration || cfg.Vault.Passage.Recipients["."][0] != "age1pq1software" ||
		len(cfg.Vault.Passage.YubiKeyRecipients) != 1 || cfg.Vault.Passage.YubiKeyRecipients[0] != "age1tagpq1example" {
		t.Fatal("existing configuration not preserved")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := addYubiKeyRecipient(dir, path, "age1tagpq1example"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("repeated registration changed YAML")
	}
}

func TestDefaultRecipientSetupKeepsConfiguration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vault.yaml")
	yml := "apiVersion: " + config.Version + "\nkind: Vault\nmetadata: {name: test}\nspec:\n  encryptedDir: /tmp/wok-test-encrypted\n  mountDir: /tmp/wok-test-mount\n  passage:\n    shellIntegration: true\n    recipients: {}\n"
	if err := os.WriteFile(path, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := addVaultRecipient(dir, path, "age1pq1software", false); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Vault.Passage.ShellIntegration || cfg.Vault.Passage.Recipients["."][0] != "age1pq1software" {
		t.Fatal("default identity configuration lost")
	}
	if err := addVaultRecipient(dir, path, "age1pq1other", false); err == nil {
		t.Fatal("must not replace an existing default recipient")
	}
}

func TestFinishVaultSetup(t *testing.T) {
	for _, name := range []string{"age", "age-keygen"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " not installed")
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "vault.yaml")
	mount := filepath.Join(dir, "mount")
	yml := "apiVersion: " + config.Version + "\nkind: Vault\nmetadata: {name: test}\nspec:\n  encryptedDir: " + filepath.Join(dir, "encrypted") + "\n  mountDir: " + mount + "\n  passage:\n    shellIntegration: true\n    recipients: {}\n"
	if err := os.WriteFile(path, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(mount, 0700); err != nil {
		t.Fatal(err)
	}
	if err := finishVaultSetup(context.Background(), dir, path, mount, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := os.ReadFile(filepath.Join(mount, "store", ".age-recipients"))
	if err != nil {
		t.Fatal(err)
	}
	if string(policy) != cfg.Vault.Passage.Recipients["."][0]+"\n" {
		t.Fatal("default recipient was not applied")
	}
	if info, err := os.Stat(filepath.Join(mount, "identities")); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("identity not created privately")
	}
}

func TestPassageWritesCannotOverwriteHardwareSecret(t *testing.T) {
	store := t.TempDir()
	if err := os.WriteFile(filepath.Join(store, "protected.age"), []byte("ciphertext"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"insert", "protected"}, {"insert", "-f", "protected"}, {"edit", "protected"},
		{"generate", "protected"}, {"mv", "one", "two"}, {"cp", "one", "two"}, {"init", "key"},
	} {
		if err := checkPassageAction(store, args); err == nil {
			t.Fatalf("%v must be blocked", args)
		}
	}

	for _, args := range [][]string{{"ls"}, {"show", "protected"}, {"protected"}, {"insert", "-m", "new"}, {"rm", "protected"}} {
		if err := checkPassageAction(store, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestDiscoverYubiKey(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$YUBI_ARGS\"\nprintf '%s' \"$YUBI_OUTPUT\"\nprintf 'Recipient: very-long-public-key\\nwarning: test warning\\n' >&2\n"
	if err := os.WriteFile(filepath.Join(dir, "age-plugin-yubikey"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("YUBI_ARGS", filepath.Join(dir, "args"))
	t.Setenv("YUBI_OUTPUT", "#    Recipient: age1tagpq1example\nAGE-PLUGIN-YUBIKEY-1TEST\n")
	var stderr bytes.Buffer
	data, recipient, err := discoverYubiKey(context.Background(), "1", "123", &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if recipient != "age1tagpq1example" || !bytes.Contains(data, []byte("AGE-PLUGIN-YUBIKEY-")) {
		t.Fatal("identity and recipient not discovered")
	}
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil || string(args) != "--identity\n--slot\n1\n--serial\n123\n" {
		t.Fatalf("incorrect plugin arguments: %q, %v", args, err)
	}
	if strings.Contains(stderr.String(), "very-long-public-key") || !strings.Contains(stderr.String(), "test warning") {
		t.Fatal("plugin warnings must remain visible without dumping the public recipient")
	}
	for _, output := range []string{
		"# Recipient: age1yubikey1legacy\nAGE-PLUGIN-YUBIKEY-1TEST\n",
		"# Recipient: age1tagpq1one\nAGE-PLUGIN-YUBIKEY-1TEST\n# Recipient: age1tagpq1two\nAGE-PLUGIN-YUBIKEY-1OTHER\n",
		"# Recipient: age1tagpq1one\n",
		"",
	} {
		t.Setenv("YUBI_OUTPUT", output)
		if _, _, err := discoverYubiKey(context.Background(), "", "", io.Discard); err == nil {
			t.Fatal("must refuse ambiguous or unsupported identity output")
		}
	}
	t.Setenv("YUBI_OUTPUT", "")
	if _, _, err := discoverYubiKey(context.Background(), "", "", io.Discard); err == nil || !strings.Contains(err.Error(), "no age identity found") {
		t.Fatalf("missing actionable zero-identity diagnostic: %v", err)
	}
}
