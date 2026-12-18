package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestValidateVaultPaths(t *testing.T) {
	root := t.TempDir()
	encrypted := filepath.Join(root, "encrypted")
	if err := os.Mkdir(encrypted, 0700); err != nil {
		t.Fatal(err)
	}

	alias := filepath.Join(root, "alias")
	if err := os.Symlink(encrypted, alias); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, encrypted, mount string
		wantErr                bool
	}{
		{"same directory", encrypted, encrypted, true},
		{"same directory through symlink", encrypted, alias, true},
		{"nested mount", encrypted, filepath.Join(encrypted, "mount"), true},
		{"symlinked nested mount", encrypted, filepath.Join(alias, "mount"), true},
		{"sibling directories", encrypted, filepath.Join(root, "encrypted-copy"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolvedEncrypted, resolvedMount, err := resolveVaultPaths(tt.encrypted, tt.mount)
			if (err != nil) != tt.wantErr {
				t.Fatalf("resolveVaultPaths() error = %v, wantErr %t", err, tt.wantErr)
			}
			if !tt.wantErr && (resolvedEncrypted != encrypted || resolvedMount != filepath.Clean(tt.mount)) {
				t.Fatalf("resolved paths = %q, %q", resolvedEncrypted, resolvedMount)
			}
		})
	}
}

func TestVaultLockSerializesLifecycle(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mount := filepath.Join(t.TempDir(), "mount")
	release, err := lockVault(mount)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	files, err := filepath.Glob(filepath.Join(os.Getenv("XDG_CACHE_HOME"), "system-setup", "*.lock"))
	if err != nil || len(files) != 1 {
		t.Fatalf("lock files: %v, %v", files, err)
	}
	file, err := os.OpenFile(files[0], os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != syscall.EWOULDBLOCK {
		t.Fatalf("expected exclusive lifecycle lock, got %v", err)
	}
	release()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("lifecycle lock not released: %v", err)
	}
}
