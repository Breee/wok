package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/wok/internal/config"
)

func TestSofkaConfigIsEditableFileReference(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, "config")
	if err := os.Mkdir(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "sofka ' literal.toml")
	if err := os.WriteFile(configPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Sources:    map[string]string{"Kubernetes": filepath.Join(configDir, "kubernetes.yaml")},
		Kubernetes: &config.Kubernetes{SofkaConfig: "sofka ' literal.toml"},
	}
	script := ShellInit(cfg) + "\nprintf '%s\\n' \"$SOFKA_CONFIG_DIR\"\n" + ShellInit(&config.Config{})
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || string(output) != configDir+"\n" {
		t.Fatalf("Sofka config reference: %v: %q, want %q", err, output, configDir)
	}
}

func TestMissingSofkaConfigWarnsAndLeavesExistingSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	script := "export SOFKA_CONFIG_DIR=existing\n" + ShellInit(&config.Config{Kubernetes: &config.Kubernetes{SofkaConfig: path}}) + "\nprintf '%s\\n' \"$SOFKA_CONFIG_DIR\"\n"
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "Sofka config not found: "+path) || !strings.HasSuffix(string(output), "existing\n") {
		t.Fatalf("missing Sofka config: %v: %s", err, output)
	}
}
