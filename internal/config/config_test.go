package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMultipleAliasResources(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "one.yaml", `apiVersion: config.wachter.sh/v1alpha1
kind: Aliases
metadata: {name: one}
spec: {gs: "git status"}
---
apiVersion: config.wachter.sh/v1alpha1
kind: Prompt
metadata: {name: prompt}
spec: {type: starship}
`)
	write(t, dir, "two.yml", `apiVersion: config.wachter.sh/v1alpha1
kind: Aliases
metadata: {name: two}
spec: {k: kubectl}
`)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Aliases["gs"] != "git status" || cfg.Aliases["k"] != "kubectl" || cfg.Prompt.Type != "starship" {
		t.Fatalf("unexpected configuration: %#v", cfg)
	}
}

func TestLoadRejectsInvalidResources(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"duplicate alias", `apiVersion: config.wachter.sh/v1alpha1
kind: Aliases
metadata: {name: one}
spec: {gs: "git status"}
---
apiVersion: config.wachter.sh/v1alpha1
kind: Aliases
metadata: {name: two}
spec: {gs: "git show"}
`, "duplicate alias"},
		{"unknown field", `apiVersion: config.wachter.sh/v1alpha1
kind: Shell
metadata: {name: shell}
spec: {promt: starship}
`, "field promt not found"},
		{"relative kubeconfig directory", `apiVersion: config.wachter.sh/v1alpha1
kind: Kubernetes
metadata: {name: kubectl}
spec: {kubeconfigDirectory: relative}
`, "kubeconfigDirectory"},
		{"unsafe schedule", `apiVersion: config.wachter.sh/v1alpha1
kind: Tools
metadata: {name: tools}
spec:
  scope: user
  cron: {enabled: true, upgrade: "* * * * ;evil"}
`, "invalid cron field"},
		{"out of range cron", `apiVersion: config.wachter.sh/v1alpha1
kind: Tools
metadata: {name: tools}
spec:
  scope: user
  cron: {enabled: true, upgrade: "90 * * * *"}
`, "invalid cron schedule"},
		{"overlapping vault", `apiVersion: config.wachter.sh/v1alpha1
kind: Vault
metadata: {name: vault}
spec: {encryptedDir: /tmp/encrypted, mountDir: /}
`, "non-overlapping"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "config.yaml", tt.input)
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestInstallHooksResourceAndValidation(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "config.yaml", `apiVersion: config.wachter.sh/v1alpha1
kind: Tools
metadata: {name: tools}
spec:
  scope: system
  items: [tool]
  hooks:
    tool:
      beforeInstall: ["printf before"]
      afterInstall: ["printf after"]
---
apiVersion: config.wachter.sh/v1alpha1
kind: APTPackages
metadata: {name: system}
spec:
  packages: [package]
  hooks:
    package:
      afterInstall: ["chmod u+s /usr/local/bin/helper"]
`)
	cfg, err := Load(dir)
	if err != nil || cfg.Tools.Hooks["tool"].BeforeInstall[0] != "printf before" || cfg.APTPackages.Hooks["package"].AfterInstall[0] != "chmod u+s /usr/local/bin/helper" {
		t.Fatalf("hook configuration: %#v, %v", cfg, err)
	}
	write(t, dir, "config.yaml", `apiVersion: config.wachter.sh/v1alpha1
kind: Tools
metadata: {name: tools}
spec:
  scope: system
  items: [tool]
  hooks:
    undeclared: {afterInstall: ["true"]}
`)
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "undeclared tool hook") {
		t.Fatalf("expected undeclared hook error, got %v", err)
	}
}

func TestInlineInstallHooksAndLiteralBlocks(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "config.yaml", `apiVersion: config.wachter.sh/v1alpha1
kind: Tools
metadata: {name: tools}
spec:
  scope: system
  items:
    - plain
    - name: tool
      hooks:
        beforeInstall:
          - |
            printf before
            printf again
        afterInstall: [printf after]
---
apiVersion: config.wachter.sh/v1alpha1
kind: APTPackages
metadata: {name: system}
spec:
  packages:
    - name: package
      hooks:
        afterInstall: [printf package]
`)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tools.Items[0].Name != "plain" || cfg.Tools.HooksFor("tool").BeforeInstall[0] != "printf before\nprintf again\n" || cfg.Tools.HooksFor("tool").AfterInstall[0] != "printf after" || cfg.APTPackages.HooksFor("package").AfterInstall[0] != "printf package" {
		t.Fatalf("inline hooks: %#v", cfg)
	}

}

func TestAPTPackagesResource(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "packages.yaml", `apiVersion: config.wachter.sh/v1alpha1
kind: APTPackages
metadata: {name: system}
spec:
  packages: [tree, nano]
`)
	cfg, err := Load(dir)
	if err != nil || cfg.APTPackages == nil || len(cfg.APTPackages.Packages) != 2 {
		t.Fatalf("APT configuration: %#v, %v", cfg, err)
	}
	write(t, dir, "packages.yaml", `apiVersion: config.wachter.sh/v1alpha1
kind: APTPackages
metadata: {name: system}
spec:
  packages: [tree, tree]
`)
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "duplicate APT package") {
		t.Fatalf("expected duplicate package error, got %v", err)
	}
}

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	got, err := ExpandHome("~")
	if err != nil || got != home {
		t.Fatalf("got %q, %v; want %q", got, err, home)
	}
	if _, err := ExpandHome("relative"); err == nil {
		t.Fatal("expected relative path to be rejected")
	}
}

func TestPassageCollectionsValidation(t *testing.T) {
	for _, spec := range []string{
		`{"../escape": [age1test]}`,
		`{"/absolute": [age1test]}`,
		`{"reader": []}`,
		`{"reader": ["recipient\ninjection"]}`,
		`{"reader": ["#comment"]}`,
	} {
		t.Run(spec, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "vault.yaml", `apiVersion: config.wachter.sh/v1alpha1
kind: Vault
metadata: {name: vault}
spec:
  encryptedDir: /tmp/encrypted
  mountDir: /tmp/mount
  passage:
    recipients: `+spec+"\n")
			if _, err := Load(dir); err == nil {
				t.Fatal("expected invalid Passage policy error")
			}
		})
	}
}

func TestSwapResourceValidation(t *testing.T) {
	load := func(spec string) (*Config, error) {
		dir := t.TempDir()
		data := "apiVersion: config.wachter.sh/v1alpha1\nkind: Swap\nmetadata: {name: swap}\nspec:\n" + spec
		if err := os.WriteFile(filepath.Join(dir, "swap.yaml"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return Load(dir)
	}
	cfg, err := load("  enabled: false\n  swapFiles: [/swap.img]\n")
	if err != nil || cfg.Swap == nil || *cfg.Swap.Enabled || !cfg.Swap.ManageFstab() || cfg.Sources["Swap"] == "" {
		t.Fatalf("%+v %v", cfg, err)
	}
	if _, err := load("  enabled: true\n"); err != nil {
		t.Fatalf("enabled without files should load: %v", err)
	}
	for _, spec := range []string{
		"  swapFiles: [/swap.img]\n",
		"  enabled: false\n",
		"  enabled: false\n  swapFiles: [swap.img]\n",
		"  enabled: false\n  swapFiles: [/a, /a]\n",
		"  enabled: false\n  swapFiles: [/a]\n  bogus: 1\n",
	} {
		if _, err := load(spec); err == nil {
			t.Errorf("expected error for %q", spec)
		}
	}
}
