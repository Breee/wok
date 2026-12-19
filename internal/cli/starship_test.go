package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/wok/internal/config"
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
		Sources: map[string]string{"Prompt": filepath.Join(configDir, "prompt.yaml")},
		Prompt:  &config.Prompt{Type: "starship", Config: "prompt ' literal.toml"},
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "starship"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	script := ShellInit(cfg) + "\nprintf '%s\\n' \"$STARSHIP_CONFIG\"\n" + ShellInit(&config.Config{})
	cmd := exec.Command("bash", "--noprofile", "--norc", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+bin)
	output, err := cmd.CombinedOutput()
	if err != nil || string(output) != configPath+"\n" {
		t.Fatalf("Starship config reference: %v: %q, want %q", err, output, configPath)
	}
}

func TestMissingStarshipConfigWarnsAndLeavesPromptUsable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	script := ShellInit(&config.Config{Prompt: &config.Prompt{Config: path}})
	output, err := exec.Command("bash", "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "Starship config not found: "+path) {
		t.Fatalf("missing Starship config: %v: %s", err, output)
	}
}
