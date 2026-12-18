package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitializeNewVaultWithInstalledGocryptfs(t *testing.T) {
	if _, err := exec.LookPath("gocryptfs"); err != nil {
		t.Skip("gocryptfs not installed")
	}
	dir := t.TempDir()
	encrypted, mount := filepath.Join(dir, "encrypted"), filepath.Join(dir, "mount")
	password := filepath.Join(dir, "test-password")
	if err := os.WriteFile(password, []byte("disposable test password\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) error {
		if name != "gocryptfs" || len(args) != 2 || args[0] != "-init" || args[1] != encrypted {
			return fmt.Errorf("unexpected initialization command")
		}
		// Only the test supplies a disposable password file; production prompts.
		return exec.Command(name, "-init", "-passfile", password, encrypted).Run()
	}
	if err := initializeVault(encrypted, mount, run); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{encrypted, mount} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0700 {
			t.Fatalf("new vault directory must be private: %v", err)
		}
	}
	if kind, err := mountedType(mount); err != nil || kind != "" {
		t.Fatal("initialization must leave the vault locked")
	}
	if err := initializeVault(encrypted, mount, run); err == nil {
		t.Fatal("initialization must not replace an existing vault")
	}
}

func TestInitializeVaultRefusesExistingData(t *testing.T) {
	for _, populated := range []string{"encrypted", "mount"} {
		t.Run(populated, func(t *testing.T) {
			dir := t.TempDir()
			encrypted, mount := filepath.Join(dir, "encrypted"), filepath.Join(dir, "mount")
			target := filepath.Join(dir, populated)
			if err := os.Mkdir(target, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(target, "existing")
			if err := os.WriteFile(path, []byte("preserve"), 0600); err != nil {
				t.Fatal(err)
			}
			called := false
			err := initializeVault(encrypted, mount, func(string, ...string) error {
				called = true
				return nil
			})
			if err == nil || called {
				t.Fatal("existing data must be refused before running initialization")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "preserve" {
				t.Fatal("existing data changed")
			}
		})
	}
}

func TestInitializeVaultVerifiesCommandResult(t *testing.T) {
	dir := t.TempDir()
	err := initializeVault(filepath.Join(dir, "encrypted"), filepath.Join(dir, "mount"), func(string, ...string) error { return nil })
	if err == nil {
		t.Fatal("successful exit without a configuration file must not report successful initialization")
	}
}

func TestAgeEnvironmentFindsCargoPluginWithoutChangingParentPath(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".cargo", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(bin, "age-plugin-yubikey")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	search := t.TempDir()
	script := "#!/bin/sh\necho 'refusing to encrypt to recipients that are not post-quantum' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(search, "age"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", search)
	env, err := ageEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command("/bin/sh", "-c", "command -v age-plugin-yubikey")
	child.Env = env
	output, err := child.Output()
	if err != nil || string(output) != path+"\n" {
		t.Fatalf("Cargo plugin not discoverable by age subprocesses: %v", err)
	}
	if os.Getenv("PATH") != search {
		t.Fatal("plugin discovery must not mutate parent environment")
	}
}

func TestAgeEnvironmentFindsInstalledCargoPlugin(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".cargo", "bin", "age-plugin-yubikey")
	info, err := os.Stat(path)
	if os.IsNotExist(err) || (err == nil && (info.IsDir() || info.Mode().Perm()&0111 == 0)) {
		t.Skip("executable Cargo plugin not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	age, err := exec.LookPath("age")
	if err != nil {
		t.Skip("age not installed")
	}
	search := filepath.Dir(age) + string(os.PathListSeparator) + "/usr/bin:/bin"
	t.Setenv("PATH", search)
	found, err := agePluginPath()
	if err != nil || found != path {
		t.Fatalf("fallback plugin path = %q, err = %v", found, err)
	}
	env, err := ageEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command("/bin/sh", "-c", "command -v age-plugin-yubikey && age-plugin-yubikey --version")
	child.Env = env
	output, err := child.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(output), path+"\n") {
		t.Fatalf("Cargo plugin not executable via child PATH: %s (%v)", output, err)
	}
	if os.Getenv("PATH") != search {
		t.Fatal("plugin discovery changed parent PATH")
	}
}
