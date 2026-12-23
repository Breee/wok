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

func TestAddToolSearchesAndWritesLiteralHooks(t *testing.T) {
	dir := t.TempDir()
	before := "# keep this comment\napiVersion: " + config.Version + "\nkind: Tools\nmetadata: {name: workstation}\nspec:\n  scope: user\n  items: [existing]\n"
	path := filepath.Join(dir, "tools.yaml")
	if err := os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	input := "2\nn\ny\nprintf first\nprintf second\n.\ny\n"
	var output bytes.Buffer
	err := addItem(context.Background(), dir, "tool", "fuzzy", strings.NewReader(input), &output, func(context.Context, string) ([]string, error) {
		return []string{"other", "fzf"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, expected := range []string{"# keep this comment", "- name: fzf", "- |-", "printf first", "printf second"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %q in saved YAML:\n%s", expected, text)
		}
	}
	cfg, err := config.Load(dir)
	if err != nil || cfg.Tools.HooksFor("fzf").AfterInstall[0] != "printf first\nprintf second" {
		t.Fatalf("saved inline hook: %#v, %v", cfg, err)
	}
}

func TestAddPackageAndRejectDuplicate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packages.yaml")
	data := "apiVersion: " + config.Version + "\nkind: APTPackages\nmetadata: {name: system}\nspec:\n  packages: [tree]\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := addItem(context.Background(), dir, "package", "nano", strings.NewReader("n\nn\ny\n"), &bytes.Buffer{}, nil); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil || len(cfg.APTPackages.Packages) != 2 || cfg.APTPackages.Packages[1].Name != "nano" {
		t.Fatalf("added package: %#v, %v", cfg, err)
	}
	if err := addItem(context.Background(), dir, "package", "nano", strings.NewReader("n\nn\n"), &bytes.Buffer{}, nil); err == nil || !strings.Contains(err.Error(), "already declared") {
		t.Fatalf("duplicate must be rejected: %v", err)
	}
}

func TestSearchUnigetUsesJSON(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$TEST_UNIGET_ARGS\"\nprintf '%s' '{\"tools\":[{\"name\":\"fzf\"},{\"name\":\"navi\"}]}'\n"
	if err := os.WriteFile(filepath.Join(dir, "uniget"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TEST_UNIGET_ARGS", log)
	names, err := searchUniget(context.Background(), "fz")
	if err != nil || strings.Join(names, ",") != "fzf,navi" {
		t.Fatalf("search: %v, %v", names, err)
	}
	args, err := os.ReadFile(log)
	if err != nil || string(args) != "--auto-update=false search fz --output json\n" {
		t.Fatalf("search invocation: %q, %v", args, err)
	}
}
