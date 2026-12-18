package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/system-setup/internal/config"
)

func TestStarshipConfigIsEditableFileReference(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, "config")
	if err := os.Mkdir(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "prompt ' literal.toml")
	if err := os.WriteFile(configPath, []byte("format = '$character'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Sources: map[string]string{"Shell": filepath.Join(configDir, "shell.yaml")},
		Shell:   &config.Shell{StarshipConfig: "prompt ' literal.toml"},
	}
	script := ShellInit(cfg) + "\nprintf '%s\\n' \"$STARSHIP_CONFIG\"\n" + ShellInit(&config.Config{})
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || string(output) != configPath+"\n" {
		t.Fatalf("Starship config reference: %v: %q, want %q", err, output, configPath)
	}
}

func TestMissingStarshipConfigWarnsAndLeavesPromptUsable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	script := ShellInit(&config.Config{Shell: &config.Shell{StarshipConfig: path}})
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "Starship config not found: "+path) {
		t.Fatalf("missing Starship config: %v: %s", err, output)
	}
}
