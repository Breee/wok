package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/system-setup/internal/config"
)

func TestSecretsAreNamespacedUnderVault(t *testing.T) {
	root := New()
	for _, command := range root.Commands() {
		switch command.Name() {
		case "add", "show", "migrate", "ls":
			t.Fatalf("secret command %q must not be at the top level", command.Name())
		}
	}
	for _, name := range []string{"insert", "show", "migrate"} {
		cmd, _, err := root.Find([]string{"vault", "secret", name})
		if err != nil || cmd.Name() != name {
			t.Fatalf("missing vault secret %s: %v", name, err)
		}
		if got := cmd.Flags().Lookup("collection").DefValue; got != "." {
			t.Fatalf("%s collection default: %s", name, got)
		}
	}
}

func TestShellInitReplacesManagedAliases(t *testing.T) {
	first := ShellInit(&config.Config{Aliases: map[string]string{
		"gone": "echo old",
		"keep": `echo 'quoted value'`,
	}})
	second := ShellInit(&config.Config{Aliases: map[string]string{
		"keep": `echo 'new value'`,
	}})
	script := first + "\n" + second + "\nalias keep\nif alias gone 2>/dev/null; then exit 1; fi\n"
	out, err := exec.Command("bash", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "new value") || strings.Contains(string(out), "old") {
		t.Fatalf("unexpected aliases: %s", out)
	}
}

func TestKubernetesShellInit(t *testing.T) {
	dir := t.TempDir()
	kube := filepath.Join(dir, "kube configs")
	if err := os.Mkdir(kube, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b.yaml", "encrypted.aes", "invalid:name", ".hidden"} {
		if err := os.WriteFile(filepath.Join(kube, name), []byte("not a real kubeconfig"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(kube, "cache"), 0700); err != nil {
		t.Fatal(err)
	}
	kuberc := filepath.Join(dir, "kuberc")
	if err := os.WriteFile(kuberc, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Sources: map[string]string{"Shell": filepath.Join(dir, "config", "shell.yaml")},
		Shell: &config.Shell{Kubernetes: &config.KubernetesShell{
			KubeconfigDirectory: kube, Kuberc: "../kuberc", Editor: "nano",
		}},
	}
	init := ShellInit(cfg)
	script := init + "\n" + init + "\nprintf 'RESULT=%s|%s|%s|%s\\n' \"$KUBECONFIG\" \"$KUBERC\" \"$KUBECTL_KUBERC\" \"$KUBE_EDITOR\"\n"
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("shell init: %v: %s", err, output)
	}
	want := "RESULT=" + filepath.Join(kube, "a") + ":" + filepath.Join(kube, "b.yaml") + "|" + kuberc + "|true|nano"
	if !strings.Contains(string(output), want) || !strings.Contains(string(output), "skipping kubeconfig path containing a colon") {
		t.Fatalf("unexpected Kubernetes environment: %s", output)
	}
}

func TestKubernetesShellPreservesExistingConfigWhenDirectoryMissing(t *testing.T) {
	t.Setenv("KUBECONFIG", "/existing/config")
	cfg := &config.Config{Shell: &config.Shell{Kubernetes: &config.KubernetesShell{KubeconfigDirectory: filepath.Join(t.TempDir(), "missing")}}}
	script := ShellInit(cfg) + "\nprintf 'RESULT=%s\\n' \"$KUBECONFIG\"\n"
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "RESULT=/existing/config") || !strings.Contains(string(output), "directory not found") {
		t.Fatalf("missing directory handling: %v: %s", err, output)
	}
}

func TestKubernetesInteractiveCompletion(t *testing.T) {
	dir := t.TempDir()
	scripts := map[string]string{
		"kubectl":    "#!/bin/sh\nprintf '%s\\n' '__start_kubectl() { :; }'\n",
		"kubeswitch": "#!/bin/sh\nprintf '%s\\n' '_kubeswitch_autocomplete() { :; }' 'complete -F _kubeswitch_autocomplete ks'\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg := &config.Config{Aliases: map[string]string{"k": "kubectl", "ks": "kubeswitch"}, Shell: &config.Shell{Kubernetes: &config.KubernetesShell{Completion: true}}}
	script := ShellInit(cfg) + "\ncomplete -p k\ncomplete -p ks\n"
	output, err := exec.Command("bash", "--noprofile", "--norc", "-ic", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "__start_kubectl k") || !strings.Contains(string(output), "_kubeswitch_autocomplete ks") {
		t.Fatalf("interactive completions: %v: %s", err, output)
	}
}

func TestStarshipInitializationFailureIsReported(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "starship"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := ShellInit(&config.Config{Shell: &config.Shell{Prompt: "starship"}})
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "starship initialization failed") {
		t.Fatalf("starship failure must be reported: %v: %s", err, output)
	}
}

func TestVaultUnlockRefusesNonemptyMount(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	encrypted := filepath.Join(dir, "encrypted")
	mount := filepath.Join(dir, "mount")
	for _, path := range []string{encrypted, mount} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(encrypted, "gocryptfs.conf"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mount, "existing-secret"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	yaml := fmt.Sprintf("apiVersion: config.wachter.sh/v1alpha1\nkind: Vault\nmetadata: {name: test}\nspec:\n  encryptedDir: %q\n  mountDir: %q\n", encrypted, mount)
	if err := os.WriteFile(filepath.Join(dir, "vault.yaml"), []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := New()
	cmd.SetArgs([]string{"--config", dir, "vault", "unlock"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "non-empty") {
		t.Fatalf("expected non-empty mount error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(mount, "existing-secret")); err != nil {
		t.Fatal(err)
	}
}

func TestTryShellIntegrationReloadAndRemoval(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	binary := filepath.Join(dir, "try")
	if err := os.WriteFile(binary, []byte(`#!/bin/sh
printf '%s\n' "$2" >> "$TRY_TEST_LOG"
printf '%s\n' 'try() { printf "%s\n" "try-ready"; }'
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TRY_TEST_LOG", log)
	directory := filepath.Join(dir, "space ' literal $HOME")
	init := ShellInit(&config.Config{Shell: &config.Shell{TryDirectory: directory}})
	script := init + "\n" + init + "\ntry\n" + ShellInit(&config.Config{}) +
		"\nif declare -F try; then exit 1; fi\n"
	output, err := exec.Command(bash, "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "try-ready") {
		t.Fatalf("try integration failed: %v: %s", err, output)
	}
	args, err := os.ReadFile(log)
	if err != nil || string(args) != directory+"\n"+directory+"\n" {
		t.Fatalf("try arguments were not passed literally: %q, %v", args, err)
	}
}

func TestTryShellIntegrationReportsMissingBinary(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	script := ShellInit(&config.Config{Shell: &config.Shell{TryDirectory: "/tmp/tries"}})
	output, err := exec.Command(bash, "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "try is configured but not installed") {
		t.Fatalf("missing try must be reported: %v: %s", err, output)
	}
}

func TestTryShellIntegrationFindsLocalBinary(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "try"), []byte("#!/bin/sh\nprintf '%s\\n' 'try() { printf local-try; }'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", home)
	script := ShellInit(&config.Config{Shell: &config.Shell{TryDirectory: "/tmp/tries"}}) + "\ntry\n"
	output, err := exec.Command(bash, "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || string(output) != "local-try" {
		t.Fatalf("local try initialization: %v: %s", err, output)
	}
}

func TestVaultShellInitOnlyRunsInteractively(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	binary := filepath.Join(dir, "setup ' literal")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$VAULT_TEST_LOG\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAULT_TEST_LOG", log)
	script := vaultShellInit(binary, filepath.Join(dir, "config ' literal"))
	if output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("shell init: %v: %s", err, output)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatal("non-interactive shell must not attempt vault unlock")
	}
}

func TestShellInitIncludesConfiguredEnsure(t *testing.T) {
	dir := t.TempDir()
	writeConfig := func(enabled bool) {
		t.Helper()
		data := fmt.Sprintf("apiVersion: config.wachter.sh/v1alpha1\nkind: Vault\nmetadata: {name: test}\nspec:\n  encryptedDir: %q\n  mountDir: %q\n  unlockOnShellInit: %t\n",
			filepath.Join(dir, "encrypted"), filepath.Join(dir, "mount"), enabled)
		if err := os.WriteFile(filepath.Join(dir, "vault.yaml"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, enabled := range []bool{false, true} {
		writeConfig(enabled)
		cmd := New()
		var output strings.Builder
		cmd.SetOut(&output)
		cmd.SetArgs([]string{"--config", dir, "shell", "init", "bash"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(output.String(), "vault ensure") != enabled {
			t.Fatalf("unlockOnShellInit=%t: wrong generated startup", enabled)
		}
	}
}

func TestConfigEnvironmentPrecedence(t *testing.T) {
	valid := t.TempDir()
	resource := "apiVersion: config.wachter.sh/v1alpha1\nkind: Shell\nmetadata: {name: test}\nspec: {}\n"
	if err := os.WriteFile(filepath.Join(valid, "shell.yaml"), []byte(resource), 0600); err != nil {
		t.Fatal(err)
	}
	invalid := filepath.Join(t.TempDir(), "missing")
	for _, tt := range []struct {
		name, wok, legacy string
		args              []string
	}{
		{"legacy", "", valid, nil},
		{"wok overrides legacy", valid, invalid, nil},
		{"flag overrides both", invalid, invalid, []string{"--config", valid}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("WOK_CONFIG", tt.wok)
			t.Setenv("SETUP_CONFIG", tt.legacy)
			cmd := New()
			cmd.SetArgs(append(tt.args, "validate"))
			var output strings.Builder
			cmd.SetOut(&output)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPassageShellRoutingAndRemoval(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "wok ' binary")
	log := filepath.Join(dir, "calls")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$PASSAGE_TEST_LOG\"\nexit 23\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PASSAGE_TEST_LOG", log)
	configDir := filepath.Join(dir, "config ' literal")
	cfg := &config.Config{Aliases: map[string]string{"p": "passage"}}
	script := "shopt -s expand_aliases\n" + ShellInit(cfg) + passageShellInit(binary, configDir) + `
pass ls
[[ $? == 23 ]] || exit 1
passage show reader/example
[[ $? == 23 ]] || exit 1
p ls
[[ $? == 23 ]] || exit 1
` + ShellInit(&config.Config{}) + `
if alias pass 2>/dev/null || alias passage 2>/dev/null || declare -F __system_setup_passage; then exit 1; fi
`
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("Passage routing: %v: %s", err, output)
	}
	calls, err := os.ReadFile(log)
	want := "--config\n" + configDir + "\nvault\npassage\nls\n" +
		"--config\n" + configDir + "\nvault\npassage\nshow\nreader/example\n" +
		"--config\n" + configDir + "\nvault\npassage\nls\n"
	if err != nil || string(calls) != want {
		t.Fatalf("commands did not route through configured WOK: %q, %v", calls, err)
	}
}
