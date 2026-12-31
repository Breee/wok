package try

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func key(p *Picker, k tea.KeyMsg) { p.Update(k) }

func typed(p *Picker, s string) {
	for _, r := range s {
		key(p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func testEntries() []Entry {
	return []Entry{
		{Name: "2025-01-01-foo", Path: "/t/foo", ModTime: now.Add(-time.Hour)},
		{Name: "2025-01-01-bar", Path: "/t/bar", ModTime: now.Add(-48 * time.Hour)},
	}
}

func TestPickerSelectAndFilter(t *testing.T) {
	p := NewPicker(testEntries(), "", now)
	key(p, tea.KeyMsg{Type: tea.KeyDown})
	key(p, tea.KeyMsg{Type: tea.KeyEnter})
	if p.Chosen != "/t/bar" {
		t.Fatalf("%+v", p)
	}
	p = NewPicker(testEntries(), "", now)
	typed(p, "bar")
	if len(p.matches) != 1 || !p.hasCreate() {
		t.Fatal(p.matches)
	}
	key(p, tea.KeyMsg{Type: tea.KeyEnter})
	if p.Chosen != "/t/bar" {
		t.Fatal(p.Chosen)
	}
}

func TestPickerCreateAndCancel(t *testing.T) {
	p := NewPicker(testEntries(), "", now)
	typed(p, "zzz")
	if len(p.matches) != 0 || p.rows() != 1 {
		t.Fatal(p.rows())
	}
	key(p, tea.KeyMsg{Type: tea.KeyEnter})
	if p.Create != "zzz" || p.Chosen != "" {
		t.Fatalf("%+v", p)
	}
	p = NewPicker(testEntries(), "", now)
	key(p, tea.KeyMsg{Type: tea.KeyEsc})
	if !p.Cancelled {
		t.Fatal("not cancelled")
	}
	p = NewPicker(testEntries(), "", now)
	key(p, tea.KeyMsg{Type: tea.KeyCtrlC})
	if !p.Cancelled {
		t.Fatal("ctrl+c")
	}
}

func TestPickerResizeView(t *testing.T) {
	p := NewPicker(testEntries(), "", now)
	p.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	if p.View() == "" {
		t.Fatal("empty view")
	}
	if got := Age(now.Add(-3*24*time.Hour), now); got != "3d" {
		t.Fatal(got)
	}
}

func setTerm(t *testing.T, colorterm, lang string) {
	t.Setenv("COLORTERM", colorterm)
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LANG", lang)
}

func TestSelectLogo(t *testing.T) {
	for _, c := range []struct {
		ct, lang string
		ansi     bool
	}{
		{"truecolor", "en_US.UTF-8", true},
		{"24bit", "C.utf8", true},
		{"truecolor", "C", false},
		{"256color", "en_US.UTF-8", false},
		{"", "", false},
	} {
		setTerm(t, c.ct, c.lang)
		t.Setenv("WOK_LOGO", "ansi")
		art, ansi := selectLogo()
		if ansi != c.ansi || (ansi && art != logoANSI) || (!ansi && art != logo) {
			t.Errorf("%+v: ansi=%v", c, ansi)
		}
	}
}

func TestLogoShownOnlyWhenLargeAndEmpty(t *testing.T) {
	for _, ct := range []string{"truecolor", ""} {
		setTerm(t, ct, "en_US.UTF-8")
		t.Setenv("WOK_LOGO", "ansi")
		p := NewPicker(testEntries(), "", now)
		if p.logoW == 0 || p.logoH == 0 {
			t.Fatal("empty logo")
		}
		line := strings.Split(strings.TrimRight(p.logo, "\n"), "\n")[1]
		p.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
		if !strings.Contains(p.View(), line) {
			t.Fatalf("%q: logo missing in large view", ct)
		}
		if ct == "truecolor" && !p.logoANSI {
			t.Fatal("expected ANSI logo")
		}
		typed(p, "f")
		if strings.Contains(p.View(), line) {
			t.Fatal("logo should hide after typing")
		}
		p = NewPicker(testEntries(), "", now)
		p.Update(tea.WindowSizeMsg{Width: p.logoW, Height: 50})
		if strings.Contains(p.View(), line) {
			t.Fatal("logo shown in narrow view")
		}
		p.Update(tea.WindowSizeMsg{Width: 120, Height: p.logoH + 5})
		if strings.Contains(p.View(), line) {
			t.Fatal("logo shown in short view")
		}
	}
}

func TestDefaultLogoIsBraille(t *testing.T) {
	setTerm(t, "truecolor", "en_US.UTF-8")
	t.Setenv("WOK_LOGO", "")
	if art, ansi := selectLogo(); ansi || art != logo {
		t.Fatal("default must be Braille")
	}
}

func TestLogoLinesWithinMeasuredWidth(t *testing.T) {
	for _, art := range []string{logo, logoANSI} {
		w, h := measure(art)
		lines := strings.Split(strings.TrimRight(art, "\n"), "\n")
		if len(lines) != h {
			t.Fatalf("lines %d != height %d", len(lines), h)
		}
		for i, l := range lines {
			if lw := lipgloss.Width(l); lw > w {
				t.Fatalf("line %d width %d > %d", i, lw, w)
			}
		}
	}
}

func TestANSILogoRenderedIntact(t *testing.T) {
	setTerm(t, "truecolor", "en_US.UTF-8")
	t.Setenv("WOK_LOGO", "ansi")
	p := NewPicker(testEntries(), "", now)
	p.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	v := p.View()
	// The frame pads/indents each line, so check line by line.
	for i, l := range strings.Split(strings.TrimRight(logoANSI, "\n"), "\n") {
		if !strings.Contains(v, l) {
			t.Fatalf("ANSI art line %d not intact in view", i)
		}
	}
	t.Logf("logo %dx%d\n%s", p.logoW, p.logoH, v)
}
