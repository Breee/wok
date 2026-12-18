package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Breee/system-setup/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func testTUI() *tuiModel {
	cfg := &config.Config{Aliases: map[string]string{"aa": "echo a", "bb": "echo b"},
		Sources: map[string]string{"Shell": "shell.yaml"}, AliasSources: map[string]string{"aa": "aliases.yaml", "bb": "other.yaml"}}
	return &tuiModel{ctx: context.Background(), view: "overview", dir: "/test/config", width: 100, height: 24,
		load: func() (*config.Config, error) { return cfg, nil }, cfg: cfg}
}

func typeKey(m *tuiModel, text string) tea.Cmd {
	_, command := m.Update(tea.KeyPressMsg{Code: []rune(text)[0], Text: text})
	return command
}

func specialKey(m *tuiModel, code rune) tea.Cmd {
	_, command := m.Update(tea.KeyPressMsg{Code: code})
	return command
}

func TestTUIResourceNavigationFilteringAndDetails(t *testing.T) {
	m := testTUI()
	for _, view := range resourceViews {
		typeKey(m, ":")
		typeKey(m, view)
		command := specialKey(m, tea.KeyEnter)
		if m.view != view {
			t.Fatalf("selector: got %s, want %s", m.view, view)
		}
		if command != nil {
			m.Update(command())
		}
	}
	command := m.selectView("aliases")
	m.Update(command())
	typeKey(m, "/")
	typeKey(m, "bb")
	specialKey(m, tea.KeyEnter)
	if rows := m.visibleRows(); len(rows) != 1 || rows[0].cells[0] != "bb" {
		t.Fatalf("filtered: %#v", rows)
	}
	specialKey(m, tea.KeyEnter)
	if !strings.Contains(m.detail, "other.yaml") {
		t.Fatalf("missing source detail: %q", m.detail)
	}
	specialKey(m, tea.KeyEscape)
	if m.detail != "" {
		t.Fatal("Esc must close details")
	}
	typeKey(m, "q")
	if m.filter != "" || m.view != "aliases" {
		t.Fatal("first q must clear filter")
	}
	typeKey(m, "q")
	if m.view != "overview" {
		t.Fatal("nested q must go back")
	}
}

func TestTUIRefreshIsCancellableAndDiscardsStaleResults(t *testing.T) {
	m := testTUI()
	m.refresh()
	stale := m.generation
	m.selectView("aliases")
	m.Update(resourceResult{generation: stale, rows: []resourceRow{{cells: []string{"stale"}}}})
	if len(m.rows) != 0 {
		t.Fatal("stale refresh overwrote selected view")
	}
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if m.busy {
		t.Fatal("Ctrl-C must cancel inspection")
	}
	m.Update(resourceResult{generation: stale + 1, rows: []resourceRow{{cells: []string{"cancelled"}}}})
	if len(m.rows) != 0 {
		t.Fatal("cancelled refresh overwrote state")
	}
}

func TestTUITableScrollResizeAndNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testTUI()
	m.view = "aliases"
	for _, name := range []string{"first", "second", "third", "fourth", "fifth", "sixth", "last"} {
		m.rows = append(m.rows, resourceRow{cells: []string{name, "echo test", "aliases.yaml"}})
	}
	m.Update(tea.WindowSizeMsg{Width: 42, Height: 9})
	for range 6 {
		typeKey(m, "j")
	}
	screen := m.View().Content
	if !strings.Contains(screen, "> last") || strings.Contains(screen, "> first") {
		t.Fatalf("selection not scrolled: %q", screen)
	}
	if strings.Contains(screen, "\x1b[") {
		t.Fatal("NO_COLOR output contains color escapes")
	}
	for _, line := range strings.Split(screen, "\n") {
		if ansi.StringWidth(line) > 42 {
			t.Fatalf("overflow: %q", line)
		}
	}
	if len(strings.Split(screen, "\n")) > 9 {
		t.Fatal("height overflow")
	}
}

func TestTUIConfirmationCancelAndFormContainNoPasswords(t *testing.T) {
	m := testTUI()
	m.view = "vault"
	typeKey(m, "l")
	if m.mode != "confirm" {
		t.Fatal("lock must confirm")
	}
	specialKey(m, tea.KeyEscape)
	if m.mode != "" || len(m.confirm) != 0 {
		t.Fatal("cancel retained destructive action")
	}
	m.view = "secrets"
	typeKey(m, "n")
	if m.mode != "insert" || len(m.form) != 3 {
		t.Fatal("missing guided insert metadata form")
	}
	m.form[1] = "service"
	specialKey(m, tea.KeyEnter)
	if strings.Join(m.confirm, " ") != "vault secret insert service --collection reader --protection software" {
		t.Fatalf("bad insert action: %#v", m.confirm)
	}
	if strings.Contains(m.View().Content, "Password:") {
		t.Fatal("TUI must delegate password entry")
	}
}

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

func TestNonInteractiveRootHelpAndExplicitTUIFailure(t *testing.T) {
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
	root = New()
	root.SetArgs([]string{"tui"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "interactive terminal") {
		t.Fatalf("explicit TUI: %v", err)
	}
}

func TestDelegatedActionRetainsErrorsButNotSecretOutput(t *testing.T) {
	child := exec.Command("sh", "-c", "printf 'disposable-plaintext-sentinel'; printf 'diagnostic failure' >&2; exit 1")
	var output bytes.Buffer
	var diagnostic bytes.Buffer
	action := &terminalAction{cmd: child}
	action.SetStdin(strings.NewReader("\n"))
	action.SetStdout(&output)
	action.SetStderr(&diagnostic)
	err := action.Run()
	if err == nil || !strings.Contains(err.Error(), "diagnostic failure") {
		t.Fatalf("error diagnostic lost: %v", err)
	}
	if strings.Contains(err.Error(), "plaintext-sentinel") {
		t.Fatal("plaintext retained in action history")
	}
	if !strings.HasSuffix(output.String(), "\x1b[2J\x1b[H\x1b[?1049l") {
		t.Fatal("delegated display not cleared")
	}
}
