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

func TestCollectionProtectionAndPolicyBoundaries(t *testing.T) {
	mount := t.TempDir()
	reader, hardware := "age1pq1softkey", "age1tagpq1hardware"
	cfg := &config.Passage{Recipients: map[string][]string{
		"reader": {reader}, "admin": {hardware}, "mixed": {hardware, reader},
	}}
	identityPath := filepath.Join(mount, "identities")
	if err := os.WriteFile(identityPath, []byte("# verified YubiKey recipient: "+hardware+"\nAGE-PLUGIN-YUBIKEY-1TEST\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for collection, recipients := range cfg.Recipients {
		dir := filepath.Join(mount, "store", collection)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".age-recipients"), []byte(strings.Join(recipients, "\n")+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		collection, protection, name string
		wantErr                      bool
	}{
		{"reader", "auto", "gitlab", false},
		{"admin", "auto", "gitlab", false},
		{"mixed", "auto", "gitlab", true},
		{"reader", "software", "gitlab", false},
		{"admin", "yubikey", "gitlab", false},
		{"reader", "yubikey", "gitlab", true},
		{"admin", "software", "gitlab", true},
		{"mixed", "yubikey", "gitlab", true},
		{"missing", "software", "gitlab", true},
		{"reader", "software", "../escape", true},
		{"reader", "software", "-option", true},
	} {
		_, _, err := collectionEntry(cfg, mount, tt.collection, tt.protection, tt.name)
		if (err != nil) != tt.wantErr {
			t.Fatalf("%s/%s/%s: %v", tt.collection, tt.protection, tt.name, err)
		}
	}
	nested := filepath.Join(mount, "store", "admin", "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, ".age-recipients"), []byte(reader+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := collectionEntry(cfg, mount, "admin", "yubikey", "nested/gitlab"); err == nil {
		t.Fatal("nested policy must not bypass the selected protection")
	}
	if err := os.WriteFile(identityPath, []byte("AGE-PLUGIN-YUBIKEY-1TEST\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := collectionEntry(cfg, mount, "admin", "auto", "gitlab"); err == nil {
		t.Fatal("automatic protection must not bypass YubiKey identity verification")
	}
	if err := os.Symlink(filepath.Join(mount, "outside"), filepath.Join(mount, "store", "reader", "linked")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := collectionEntry(cfg, mount, "reader", "software", "linked/gitlab"); err == nil {
		t.Fatal("symlinked secret paths must be refused")
	}
}

func TestDefaultCollectionWithInstalledPassage(t *testing.T) {
	for _, tool := range []string{"age", "age-keygen", "passage"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	ctx := context.Background()
	mount := t.TempDir()
	recipient, err := createSoftwareIdentity(ctx, filepath.Join(mount, "identities"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Passage{Recipients: map[string][]string{".": {recipient}}}
	if err := reconcilePolicies(filepath.Join(mount, "store"), cfg, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	entry, path, err := collectionEntry(cfg, mount, ".", "auto", "example")
	if err != nil {
		t.Fatal(err)
	}
	if err := requireNewSecret(path); err != nil {
		t.Fatal(err)
	}
	const secret = "disposable example\nsecond line\n"
	if err := passageRun(ctx, mount, []string{"insert", "-m", entry}, strings.NewReader(secret), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := passageRun(ctx, mount, []string{"show", entry}, nil, &output, io.Discard); err != nil {
		t.Fatal(err)
	}
	if output.String() != secret {
		t.Fatalf("secret roundtrip did not preserve content")
	}
}

func TestVerifiedSecretMigrationWithRealAge(t *testing.T) {
	t.Run("fixture", func(t *testing.T) { testSecretMigration(t, false) })
	t.Run("installed Passage", func(t *testing.T) {
		if _, err := exec.LookPath("passage"); err != nil {
			t.Skip("Passage not installed")
		}
		testSecretMigration(t, true)
	})
}

func testSecretMigration(t *testing.T, installedPassage bool) {
	t.Helper()
	for _, tool := range []string{"age", "age-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	mount := t.TempDir()
	ctx := context.Background()
	identities := filepath.Join(mount, "identities")
	first, err := createSoftwareIdentity(ctx, identities)
	if err != nil {
		t.Fatal(err)
	}
	secondPath := filepath.Join(mount, "second-identities")
	second, err := createSoftwareIdentity(ctx, secondPath)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(identities)
	if err != nil {
		t.Fatal(err)
	}
	addition, err := os.ReadFile(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := appendIdentity(identities, old, addition); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Passage{Recipients: map[string][]string{"reader": {first}, "backup": {second}}}
	if err := reconcilePolicies(filepath.Join(mount, "store"), cfg, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(mount, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	// Passage is not installed by tests. This fixture uses real age and its
	// published show/insert -m interface, not a substitute encryption format.
	script := `#!/bin/sh
set -eu
action="$1"; shift
case "$action" in
  insert)
    test "$1" = "-m"; shift
    target="$PASSAGE_DIR/$1.age"
    test ! -e "$target"
    dir=$(dirname "$target")
    mkdir -p "$dir"
    while test ! -f "$dir/.age-recipients"; do dir=$(dirname "$dir"); done
    exec age -R "$dir/.age-recipients" -o "$target"
    ;;
  show)
    if test "${TEST_CORRUPT:-}" = "$1"; then printf corrupted; exit 0; fi
    exec age -d -i "$PASSAGE_IDENTITIES_FILE" "$PASSAGE_DIR/$1.age"
    ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "passage"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if !installedPassage {
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	sourceEntry, sourcePath, err := collectionEntry(cfg, mount, "reader", "software", "gitlab")
	if err != nil {
		t.Fatal(err)
	}
	secret := "disposable password\nsecond line\n\n"
	if err := passageRun(ctx, mount, []string{"insert", "-m", sourceEntry}, strings.NewReader(secret), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	targetEntry, targetPath, err := collectionEntry(cfg, mount, "backup", "software", "gitlab")
	if err != nil {
		t.Fatal(err)
	}
	var messages bytes.Buffer
	if err := migrateSecret(ctx, mount, sourceEntry, sourcePath, targetEntry, targetPath, false, &messages); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sourcePath); err != nil {
		t.Fatal("copy migration must retain source")
	}
	var recovered bytes.Buffer
	if err := passageRun(ctx, mount, []string{"show", targetEntry}, nil, &recovered, io.Discard); err != nil || recovered.String() != secret {
		t.Fatal("migration did not preserve the exact multiline password")
	}
	if strings.Contains(messages.String(), "disposable password") {
		t.Fatal("migration leaked plaintext in diagnostics")
	}
	if err := migrateSecret(ctx, mount, sourceEntry, sourcePath, targetEntry, targetPath, true, &messages); err == nil {
		t.Fatal("migration must not overwrite an existing destination")
	}
	if !installedPassage {
		t.Setenv("TEST_CORRUPT", "backup/corrupt")
		if err := migrateSecret(ctx, mount, sourceEntry, sourcePath, "backup/corrupt", filepath.Join(mount, "store", "backup", "corrupt.age"), true, &messages); err == nil {
			t.Fatal("verification mismatch must fail")
		}
		if _, err := os.Stat(sourcePath); err != nil {
			t.Fatal("failed verification must preserve source")
		}
		t.Setenv("TEST_CORRUPT", "")
	}
	if err := migrateSecret(ctx, mount, sourceEntry, sourcePath, "backup/moved", filepath.Join(mount, "store", "backup", "moved.age"), true, &messages); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sourcePath); !os.IsNotExist(err) {
		t.Fatal("verified move must remove original only after successful destination decryption")
	}
}
