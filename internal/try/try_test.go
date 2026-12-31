package try

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var now = time.Date(2025, 3, 4, 12, 0, 0, 0, time.UTC)

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Foo Bar!!": "foo-bar", "--a__b--": "a-b", "!!!": ""} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q)=%q want %q", in, got, want)
		}
	}
}

func TestCreate(t *testing.T) {
	base := filepath.Join(t.TempDir(), "tries")
	p, err := Create(base, "My Idea", now)
	if err != nil || filepath.Base(p) != "2025-03-04-my-idea" {
		t.Fatal(p, err)
	}
	if info, _ := os.Stat(p); info.Mode().Perm() != 0700 {
		t.Fatal(info.Mode())
	}
	if _, err := Create(base, "my idea", now); err == nil {
		t.Fatal("expected exists error")
	}
	if _, err := Create(base, "!!", now); err == nil {
		t.Fatal("expected invalid error")
	}
	a, err := Create(base, "", now)
	b, err2 := Create(base, "", now)
	if err != nil || err2 != nil || a != b || filepath.Base(a) != "2025-03-04-untitled" {
		t.Fatal(a, b, err, err2)
	}
}

func TestList(t *testing.T) {
	base := t.TempDir()
	os.Mkdir(filepath.Join(base, "a"), 0700)
	os.Mkdir(filepath.Join(base, ".hidden"), 0700)
	os.WriteFile(filepath.Join(base, "file"), nil, 0600)
	got, err := List(base)
	if err != nil || len(got) != 1 || got[0].Name != "a" {
		t.Fatal(got, err)
	}
	got, err = List(filepath.Join(base, "missing"))
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestRank(t *testing.T) {
	es := []Entry{
		{Name: "b-foo", ModTime: now.Add(-240 * time.Hour)},
		{Name: "a-foo", ModTime: now.Add(-240 * time.Hour)},
		{Name: "c-foo", ModTime: now.Add(-time.Hour)},
		{Name: "bar", ModTime: now},
	}
	got := Rank(es, "FOO", now)
	if len(got) != 3 || got[0].Name != "c-foo" || got[1].Name != "a-foo" || got[2].Name != "b-foo" {
		t.Fatal(got)
	}
	if got := Rank(es, "", now); len(got) != 4 {
		t.Fatal(got)
	}
	if got := Rank(es, "bf", now); len(got) != 1 || got[0].Name != "b-foo" {
		t.Fatal(got)
	}
}

func TestNameFromURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/user/repo.git": "user-repo",
		"git@github.com:User/Repo.git":     "user-repo",
		"ssh://git@host.io/a/b/c/d":        "c-d",
		"https://host.io/repo":             "repo",
	} {
		if got, err := NameFromURL(in); err != nil || got != want {
			t.Errorf("%s: %q %v want %q", in, got, err, want)
		}
	}
}
