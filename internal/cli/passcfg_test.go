package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestPassageHonoursRootConfig(t *testing.T) {
	for _, env := range []bool{false, true} {
		dir := t.TempDir()
		root := New()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		if env {
			t.Setenv("WOK_CONFIG", dir)
			root.SetArgs([]string{"vault", "passage", "ls"})
		} else {
			root.SetArgs([]string{"--config", dir, "vault", "passage", "ls"})
		}
		err := root.Execute()
		if err != nil && strings.Contains(err.Error(), "lstat config") {
			t.Fatalf("env=%v config not honoured: %v", env, err)
		}
	}
}
