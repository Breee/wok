// Package try manages dated experiment directories.
package try

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Entry struct {
	Name    string
	Path    string
	ModTime time.Time
}

// Slug lowercases s and collapses runs of non [a-z0-9] into '-'.
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	return b.String()
}

func datePrefix(now time.Time) string { return now.Format("2006-01-02") }

// Create makes base/YYYY-MM-DD-slug. An empty name uses "untitled" and reuses it.
func Create(base, name string, now time.Time) (string, error) {
	if base == "" {
		return "", fmt.Errorf("try directory is empty")
	}
	reuse := false
	slug := Slug(name)
	if strings.TrimSpace(name) == "" {
		slug, reuse = "untitled", true
	} else if slug == "" {
		return "", fmt.Errorf("invalid experiment name %q", name)
	}
	path := filepath.Join(base, datePrefix(now)+"-"+slug)
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", fmt.Errorf("create try directory: %w", err)
	}
	if info, err := os.Stat(path); err == nil {
		if reuse && info.IsDir() {
			return path, nil
		}
		return "", fmt.Errorf("%s already exists", path)
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return "", fmt.Errorf("create experiment directory: %w", err)
	}
	return path, nil
}

// List returns visible directories in base. A missing base yields no entries.
func List(base string) ([]Entry, error) {
	items, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read try directory: %w", err)
	}
	var out []Entry
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".") {
			continue
		}
		path := filepath.Join(base, item.Name())
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		out = append(out, Entry{Name: item.Name(), Path: path, ModTime: info.ModTime()})
	}
	return out, nil
}

// fuzzy returns a score for a case-insensitive subsequence match.
func fuzzy(name, query string) (float64, bool) {
	n, q := []rune(strings.ToLower(name)), []rune(strings.ToLower(query))
	score, qi, prev := 0.0, 0, -2
	for i, r := range n {
		if qi < len(q) && r == q[qi] {
			score++
			if prev == i-1 {
				score += 1 // consecutive bonus
			}
			if i == 0 || n[i-1] == '-' {
				score += 0.5
			}
			prev = i
			qi++
		}
	}
	return score, qi == len(q)
}

// Match is a ranked entry with its total score.
type Match struct {
	Entry
	Score float64
}

// Rank filters by fuzzy query and orders by score plus recency.
func Rank(entries []Entry, query string, now time.Time) []Entry {
	ms := RankScored(entries, query, now)
	out := make([]Entry, len(ms))
	for i, m := range ms {
		out[i] = m.Entry
	}
	return out
}

// RankScored is Rank that also returns scores.
func RankScored(entries []Entry, query string, now time.Time) []Match {
	query = strings.TrimSpace(query)
	var list []Match
	for _, e := range entries {
		s := 0.0
		if query != "" {
			var ok bool
			if s, ok = fuzzy(e.Name, query); !ok {
				continue
			}
		}
		hours := math.Max(now.Sub(e.ModTime).Hours(), 0)
		list = append(list, Match{e, s + 1/(1+hours/24)})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Score != list[j].Score {
			return list[i].Score > list[j].Score
		}
		return list[i].Name < list[j].Name
	})
	return list
}

// Age formats the time since t compactly (e.g. 5m, 2h, 3d).
func Age(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return fmt.Sprintf("%dmo", int(d.Hours()/24/30))
}

// IsCloneURL reports whether s looks like a git remote.
func IsCloneURL(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "git@") || strings.HasPrefix(s, "ssh://")
}

// NameFromURL turns a git URL into "user-repo".
func NameFromURL(url string) (string, error) {
	u := url
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	u = strings.TrimSuffix(strings.TrimRight(u, "/"), ".git")
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	u = strings.ReplaceAll(u, ":", "/")
	var parts []string
	for _, p := range strings.Split(u, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	} else if len(parts) == 2 && !strings.Contains(parts[0], ".") && !strings.Contains(parts[0], "@") {
		// already user/repo
	} else if len(parts) >= 1 {
		parts = parts[len(parts)-1:]
	}
	slug := Slug(strings.Join(parts, "-"))
	if slug == "" {
		return "", fmt.Errorf("cannot derive a name from %q", url)
	}
	return slug, nil
}

// Clone runs git clone into base/YYYY-MM-DD-name.
func Clone(base, url, name string, now time.Time) (string, error) {
	if name == "" {
		var err error
		if name, err = NameFromURL(url); err != nil {
			return "", err
		}
	} else if name = Slug(name); name == "" {
		return "", fmt.Errorf("invalid clone name")
	}
	if strings.HasPrefix(url, "-") {
		return "", fmt.Errorf("invalid URL %q", url)
	}
	path := filepath.Join(base, datePrefix(now)+"-"+name)
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("%s already exists", path)
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", fmt.Errorf("create try directory: %w", err)
	}
	cmd := exec.Command("git", "clone", "--", url, path)
	cmd.Stdout = os.Stderr // stdout is reserved for the path
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git clone %s: %w", url, err)
	}
	return path, nil
}
