package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Breee/system-setup/internal/config"
)

func TestCDRClonesMissingRepositoryAndReusesExisting(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	repos := filepath.Join(dir, "repos with spaces")
	log := filepath.Join(dir, "git.log")
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$CDR_TEST_LOG\"\n[ \"$1\" = clone ] || exit 2\nmkdir -p \"$3\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CDR_TEST_LOG", log)
	init := ShellInit(&config.Config{Shell: &config.Shell{ReposDirectory: repos}})
	script := init + `
cdr https://github.com/crossplane-contrib/provider-keycloak || exit
first=$PWD
cd /
cdr https://example.com/group/project.git || exit
second=$PWD
cdr git@example.com:group/project || exit
[ "$PWD" = "$second" ] || exit 3
cd /
cdr ssh://git@example.com:2222/group/other || exit
printf 'DIRS=%s|%s\n' "$first" "$PWD"
` + ShellInit(&config.Config{}) + `
if declare -F cdr >/dev/null; then exit 4; fi
`
	output, err := exec.Command(bash, "--noprofile", "--norc", "-c", script).CombinedOutput()
	want := "DIRS=" + filepath.Join(repos, "github.com/crossplane-contrib/provider-keycloak") + "|" + filepath.Join(repos, "example.com/group/other") + "\n"
	if err != nil || string(output) != want {
		t.Fatalf("cdr: %v: %q, want %q", err, output, want)
	}
	calls, err := os.ReadFile(log)
	if err != nil || string(calls) != "clone https://github.com/crossplane-contrib/provider-keycloak "+filepath.Join(repos, "github.com/crossplane-contrib/provider-keycloak")+"\nclone https://example.com/group/project.git "+filepath.Join(repos, "example.com/group/project")+"\nclone ssh://git@example.com:2222/group/other "+filepath.Join(repos, "example.com/group/other")+"\n" {
		t.Fatalf("unexpected git operations: %q, %v", calls, err)
	}
}

func TestCDRRejectsInvalidInputAndDoesNotEnterFailedClone(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nexit 23\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := ShellInit(&config.Config{Shell: &config.Shell{ReposDirectory: filepath.Join(dir, "repos")}}) + `
before=$PWD
if cdr https://example.com/group/missing >/dev/null 2>&1; then exit 1; fi
[ "$PWD" = "$before" ] || exit 2
if cdr https://example.com/../escape >/dev/null 2>&1; then exit 3; fi
`
	output, err := exec.Command(bash, "--noprofile", "--norc", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("invalid cdr behavior: %v: %s", err, output)
	}
}
