package main

import (
	"strings"
	"testing"
)

func TestVersionString(t *testing.T) {
	if got := versionString(); got != "dev" && !strings.HasPrefix(got, "v") {
		t.Fatalf("unexpected development version %q", got)
	}
	original := version
	version = "1.2.3"
	t.Cleanup(func() { version = original })
	if got := versionString(); got != "1.2.3" {
		t.Fatalf("release version: got %q", got)
	}
}
