package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/wok/internal/config"
)

func TestListSecretsFreshStoreAndUnsafePaths(t *testing.T) {
	store := filepath.Join(t.TempDir(), "store")
	entries, err := listSecrets(store)
	if err != nil || len(entries) != 0 {
		t.Fatalf("missing store: %v, %v", entries, err)
	}
	if err := os.MkdirAll(filepath.Join(store, "reader"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"reader/z.age", "reader/a.age", "reader/.ignored.age", ".age-recipients", "other.txt"} {
		if err := os.WriteFile(filepath.Join(store, file), []byte("not decrypted"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err = listSecrets(store)
	if err != nil || strings.Join(entries, ",") != "reader/a,reader/z" {
		t.Fatalf("names: %v, %v", entries, err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(store, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := listSecrets(store); err == nil {
		t.Fatal("symlink must be refused")
	}
}

func aliasFixture(t *testing.T) (string, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "aliases.yaml")
	data := []byte("apiVersion: " + config.Version + "\nkind: Aliases\nmetadata: {name: test}\nspec:\n  aa: echo old\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return dir, path, data
}

func TestEditValidatesBeforeSaveAndDoesNotApply(t *testing.T) {
	for _, scenario := range []string{"invalid", "cancel", "save"} {
		t.Run(scenario, func(t *testing.T) {
			dir, path, before := aliasFixture(t)
			editor := filepath.Join(t.TempDir(), "editor")
			script := "#!/bin/sh\nsed -i 's/echo old/echo new/' \"$1\"\n"
			if scenario == "invalid" {
				script = "#!/bin/sh\nprintf '\\nunknown: true\\n' >> \"$1\"\n"
			}
			if err := os.WriteFile(editor, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("VISUAL", editor)
			answer := "n\n"
			if scenario == "save" {
				answer = "y\n"
			}
			input, err := os.CreateTemp(t.TempDir(), "answer")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			if _, err := input.WriteString(answer); err != nil {
				t.Fatal(err)
			}
			if _, err := input.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			err = editResource(context.Background(), dir, path, input, &out, &out)
			if scenario == "invalid" && err == nil {
				t.Fatal("invalid configuration must not save")
			}
			if scenario != "invalid" && err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "save" {
				if !strings.Contains(string(after), "echo new") {
					t.Fatal("explicit save missing")
				}
				if _, err := config.Load(dir); err != nil {
					t.Fatal(err)
				}
			} else if !bytes.Equal(after, before) {
				t.Fatal("cancel/validation failure changed original")
			}
		})
	}
}

func TestSaveRefusesConcurrentChangeAndSymlink(t *testing.T) {
	_, path, before := aliasFixture(t)
	if err := os.WriteFile(path, []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveResource(path, before, []byte("replacement")); err == nil {
		t.Fatal("concurrent change overwritten")
	}
	link := filepath.Join(t.TempDir(), "linked.yaml")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := saveResource(link, []byte("external change"), []byte("replacement")); err == nil {
		t.Fatal("symlink overwritten")
	}
}

func TestNonInteractiveRootHelp(t *testing.T) {
	root := New()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "Workstation") {
		t.Fatal("noninteractive root did not show help")
	}
}
