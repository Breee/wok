package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/system-setup/internal/config"
)

func TestVaultDoctorReportsMissingDependenciesWithoutExecuting(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	encrypted := filepath.Join(dir, "encrypted")
	for _, path := range []string{bin, encrypted} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"age", "age-keygen", "passage", "gocryptfs", "fusermount3"} {
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", dir)
	if err := os.WriteFile(filepath.Join(encrypted, "gocryptfs.conf"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Vault: &config.Vault{
		EncryptedDir: encrypted, MountDir: filepath.Join(dir, "mount"),
		Passage: &config.Passage{Recipients: map[string][]string{"admin": {"age1tagpq1test"}}},
	}}
	var out bytes.Buffer
	if err := vaultDoctor(cfg, &out); err == nil {
		t.Fatal("expected missing YubiKey plugin error")
	}
	for _, want := range []string{"FAIL installed age-plugin-yubikey", "OK   installed passage", "vault locked", "not tested"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing diagnostic %q: %s", want, out.String())
		}
	}
	cfg.Vault.Passage = nil
	out.Reset()
	if err := vaultDoctor(cfg, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "WARN no recipient policies") {
		t.Fatal("expected unconfigured policy warning")
	}
	if err := os.Remove(filepath.Join(encrypted, "gocryptfs.conf")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := vaultDoctor(cfg, &out); err == nil || !strings.Contains(out.String(), "FAIL existing gocryptfs configuration") {
		t.Fatal("expected missing configuration diagnostic")
	}
}

func TestDoctorPrivateFileChecks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "identities")
	if err := os.WriteFile(path, []byte("not parsed or disclosed"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := regularVaultFile(path, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := regularVaultFile(path, true); err == nil {
		t.Fatal("expected unsafe identity permissions error")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := regularVaultFile(link, true); err == nil {
		t.Fatal("expected symlink refusal")
	}
}

func TestDoctorYubiKeyRecipients(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identities")
	data := "# verified YubiKey recipient: age1tagpq1first\nAGE-PLUGIN-YUBIKEY-1FIRST\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	policies := &config.Passage{
		Recipients:        map[string][]string{".": {"age1pq1software"}},
		YubiKeyRecipients: []string{"age1tagpq1first"},
	}
	var out bytes.Buffer
	doctorYubiKeyAssociations(&out, policies, path)
	doctorMixedRecipients(&out, policies)
	if !strings.Contains(out.String(), "OK   hybrid") || strings.Contains(out.String(), "WARN") {
		t.Fatalf("separate registered hardware and software must be reported correctly: %s", out.String())
	}
	out.Reset()
	policies.YubiKeyRecipients = append(policies.YubiKeyRecipients, "age1tagpq1missing")
	doctorYubiKeyAssociations(&out, policies, path)
	if !strings.Contains(out.String(), "WARN") {
		t.Fatal("an unverified recipient must be reported")
	}
	out.Reset()
	policies.Recipients["mixed"] = []string{"age1pq1software", "age1tagpq1first"}
	doctorMixedRecipients(&out, policies)
	if !strings.Contains(out.String(), "WARN") {
		t.Fatal("a mixed recipient policy must be reported")
	}
}
