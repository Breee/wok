package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSoftwareIdentityCreationPreservesExistingKeys(t *testing.T) {
	if _, err := exec.LookPath("age-keygen"); err != nil {
		t.Skip("age-keygen not installed")
	}
	path := filepath.Join(t.TempDir(), "identities")
	existing := []byte("# existing hardware identity\nAGE-PLUGIN-YUBIKEY-1TEST\n")
	if err := os.WriteFile(path, existing, 0600); err != nil {
		t.Fatal(err)
	}
	recipient, err := createSoftwareIdentity(context.Background(), path)
	if err != nil || !strings.HasPrefix(recipient, "age1pq1") {
		t.Fatalf("create software key: %v", err)
	}
	lookup, err := SoftwarePublicRecipient(context.Background(), path)
	if err != nil || lookup != recipient {
		t.Fatalf("public recipient lookup: recipient=%q lookup=%q err=%v", recipient, lookup, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(data, existing) || !bytes.Contains(data, []byte("AGE-SECRET-KEY-")) {
		t.Fatal("existing hardware identity was not preserved")
	}
	if _, err := createSoftwareIdentity(context.Background(), path); err == nil {
		t.Fatal("repeat setup must refuse to accumulate software keys")
	}
	again, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(again, data) {
		t.Fatal("repeat setup changed the existing identity file")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("identities file must remain private")
	}
}

func TestSoftwareIdentityRefusesUnsafeExistingFile(t *testing.T) {
	for _, scenario := range []string{"symlink", "public permissions", "encrypted format"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "identities")
			switch scenario {
			case "symlink":
				if err := os.Symlink(filepath.Join(dir, "outside"), path); err != nil {
					t.Fatal(err)
				}
			case "public permissions":
				if err := os.WriteFile(path, []byte("# identity"), 0644); err != nil {
					t.Fatal(err)
				}
			case "encrypted format":
				if err := os.WriteFile(path, []byte("-----BEGIN AGE ENCRYPTED FILE-----"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := createSoftwareIdentity(context.Background(), path); err == nil {
				t.Fatal("expected refusal before key generation")
			}
		})
	}
}

func TestYubiKeyRegistrationRejectsUnexpectedExports(t *testing.T) {
	for _, input := range []string{"", "# comment", "AGE-SECRET-KEY-1TEST", "AGE-PLUGIN-YUBIKEY-1A\nAGE-PLUGIN-YUBIKEY-1B", "AGE-PLUGIN-YUBIKEY-1A\nunexpected"} {
		if err := validateYubiKeyIdentity([]byte(input)); err == nil {
			t.Fatal("expected invalid hardware identity export error")
		}
	}
	if err := validateYubiKeyIdentity([]byte("# exported\nAGE-PLUGIN-YUBIKEY-1TEST\n")); err != nil {
		t.Fatal(err)
	}
}

func TestYubiKeyRegistrationRequiresSuccessfulProof(t *testing.T) {
	dir := t.TempDir()
	identityPath := filepath.Join(dir, "identities")
	original := []byte("# existing\nAGE-SECRET-KEY-1TEST\n")
	if err := os.WriteFile(identityPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	// Simulate plugin failure without needing or provisioning a hardware device.
	if err := os.WriteFile(filepath.Join(bin, "age"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	err := registerYubiKeyIdentity(context.Background(), identityPath, []byte("AGE-PLUGIN-YUBIKEY-1TEST\n"), "age1tagpq1test")
	if err == nil {
		t.Fatal("registration must fail without a successful encryption/decryption proof")
	}
	got, err := os.ReadFile(identityPath)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatal("failed registration changed existing keys")
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".identity-check-*"))
	if err != nil || len(matches) != 0 {
		t.Fatal("registration left temporary identity files")
	}
}

func TestYubiKeyRegistrationPreservesKeysAndRejectsMismatchedProof(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "identities")
	old := []byte("# existing software identity\nAGE-SECRET-KEY-1TEST\n")
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	// This tests registration orchestration only, not hardware cryptography.
	script := `#!/bin/sh
if [ "$2" = "age1lvyvwawkr0mcnnnncaghunadrqkmuf9e6507x9y920xxpp866cnql7dp2z" ]; then
  echo 'refusing to encrypt to recipients that are not post-quantum' >&2
  exit 1
fi
test "$AGE_PQC_REQUIRED" = YES || exit 1
test -z "${AGE_PQC_WARNINGS+x}" || exit 1
if [ "$1" = '-d' ] && [ "$TEST_MISMATCH" = 1 ]; then printf wrong; else /bin/cat; fi
`
	if err := os.WriteFile(filepath.Join(bin, "age"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", dir)
	t.Setenv("AGE_PQC_REQUIRED", "ALLOW_INSECURE")
	t.Setenv("AGE_PQC_WARNINGS", "OFF")
	t.Setenv("TEST_MISMATCH", "1")
	identity := []byte("AGE-PLUGIN-YUBIKEY-1TEST\n")
	if err := registerYubiKeyIdentity(context.Background(), path, identity, "age1tagpq1test"); err == nil {
		t.Fatal("mismatched proof must fail")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, old) {
		t.Fatal("mismatched proof changed existing keys")
	}
	t.Setenv("TEST_MISMATCH", "0")
	if err := registerYubiKeyIdentity(context.Background(), path, identity, "age1tagpq1test"); err != nil {
		t.Fatal(err)
	}
	if err := registerYubiKeyIdentity(context.Background(), path, identity, "age1tagpq1test"); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(got, old) || bytes.Count(got, identity) != 1 {
		t.Fatal("registration must preserve existing keys without duplicating hardware identities")
	}
}
