package try

import (
	_ "embed"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

//go:embed logo.txt
var logo string

//go:embed logo-dark.ans
var logoANSI string

// minListRows is how many list rows must remain beside the logo.
const minListRows = 3

// selectLogo returns the clean Braille logo by default. The ANSI half-block
// art only uses foreground colors (near-black 15,15,15 on a default
// background) and is designed for a dark background, so it looks garbled on
// many terminals. It is opt-in via WOK_LOGO=ansi on a truecolor UTF-8 terminal.
func selectLogo() (art string, ansi bool) {
	if strings.ToLower(os.Getenv("WOK_LOGO")) != "ansi" {
		return logo, false
	}
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	if ct != "truecolor" && ct != "24bit" {
		return logo, false
	}
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		v := strings.ToLower(os.Getenv(k))
		if strings.Contains(v, "utf-8") || strings.Contains(v, "utf8") {
			return logoANSI, true
		}
	}
	return logo, false
}

func measure(art string) (w, h int) {
	art = strings.TrimRight(art, "\n")
	if strings.TrimSpace(art) == "" {
		return 0, 0
	}
	return lipgloss.Width(art), strings.Count(art, "\n") + 1
}

var (
	logoSty   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "125", Dark: "212"})
	accent    = lipgloss.Color("212")
	frame     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).Padding(0, 1)
	titleSty  = lipgloss.NewStyle().Bold(true).Foreground(accent)
	selSty    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("57"))
	dimSty    = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	createSty = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
)

// Picker is the bubbletea model for choosing or creating an experiment.
type Picker struct {
	entries       []Entry
	matches       []Match
	input         textinput.Model
	now           time.Time
	cursor        int
	offset        int
	width, height int
	logo          string
	logoANSI      bool
	logoW, logoH  int
	// Result: Chosen is an existing path; Create is a name to create.
	Chosen    string
	Create    string
	Cancelled bool
}

func NewPicker(entries []Entry, query string, now time.Time) *Picker {
	in := textinput.New()
	in.Prompt = "› "
	in.Placeholder = "type to filter or name a new experiment"
	in.SetValue(query)
	in.CursorEnd()
	in.Focus()
	p := &Picker{entries: entries, input: in, now: now, width: 80, height: 24}
	p.logo, p.logoANSI = selectLogo()
	p.logoW, p.logoH = measure(p.logo)
	p.refilter()
	return p
}

// hasCreate reports whether the "+ create" row is shown.
func (p *Picker) hasCreate() bool {
	q := strings.TrimSpace(p.input.Value())
	if q == "" {
		return false
	}
	for _, m := range p.matches {
		if m.Name == q {
			return false
		}
	}
	return Slug(q) != ""
}

func (p *Picker) rows() int {
	n := len(p.matches)
	if p.hasCreate() {
		n++
	}
	return n
}

func (p *Picker) refilter() {
	p.matches = RankScored(p.entries, p.input.Value(), p.now)
	p.cursor, p.offset = 0, 0
}

func (p *Picker) visible() int {
	v := p.height - 8 // border, header, input, footer, spacing
	if p.showLogo() {
		v -= p.logoH + 2
	}
	if v > 15 {
		v = 15
	}
	if v < 3 {
		v = 3
	}
	return v
}

// showLogo reports whether the start view logo fits and applies.
func (p *Picker) showLogo() bool {
	if p.input.Value() != "" || p.logoW == 0 {
		return false
	}
	// frame: border+padding = 4 columns; chrome besides list/logo = 8 rows, plus 2 logo spacing rows.
	return p.width >= p.logoW+4 && p.height >= p.logoH+2+8+minListRows
}

func (p *Picker) Init() tea.Cmd { return textinput.Blink }

func (p *Picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		p.input.Width = max(10, msg.Width-10)
		p.scroll()
		return p, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "esc", "ctrl+c":
			p.Cancelled = true
			return p, tea.Quit
		case "up", "ctrl+p":
			if p.cursor > 0 {
				p.cursor--
			}
			p.scroll()
			return p, nil
		case "down", "ctrl+n":
			if p.cursor < p.rows()-1 {
				p.cursor++
			}
			p.scroll()
			return p, nil
		case "enter":
			if p.rows() == 0 {
				return p, nil
			}
			if p.cursor < len(p.matches) {
				p.Chosen = p.matches[p.cursor].Path
			} else {
				p.Create = strings.TrimSpace(p.input.Value())
			}
			return p, tea.Quit
		}
	}
	before := p.input.Value()
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	if p.input.Value() != before {
		p.refilter()
	}
	return p, cmd
}

func (p *Picker) scroll() {
	v := p.visible()
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+v {
		p.offset = p.cursor - v + 1
	}
}

func (p *Picker) View() string {
	w := max(30, p.width-4)
	var b strings.Builder
	if p.showLogo() {
		art := strings.TrimRight(p.logo, "\n")
		if !p.logoANSI {
			art = logoSty.Render(art)
		}
		b.WriteString(art + "\n\n")
	}
	b.WriteString(titleSty.Render("try") + dimSty.Render("  experiments") + "\n")
	b.WriteString(p.input.View() + "\n\n")
	rows, v := p.rows(), p.visible()
	if rows == 0 {
		b.WriteString(dimSty.Render("  no experiments yet") + "\n")
	}
	end := min(rows, p.offset+v)
	for i := p.offset; i < end; i++ {
		var line string
		if i < len(p.matches) {
			m := p.matches[i]
			meta := fmt.Sprintf("%5s  %5.1f", Age(m.ModTime, p.now), m.Score)
			name := truncate(m.Name, max(5, w-len(meta)-4))
			pad := strings.Repeat(" ", max(1, w-4-lipgloss.Width(name)-len(meta)))
			if i == p.cursor {
				line = selSty.Render("▸ " + name + pad + meta)
			} else {
				line = "  " + name + pad + dimSty.Render(meta)
			}
		} else {
			text := "+ create " + strings.TrimSpace(p.input.Value())
			text = truncate(text, w-4)
			if i == p.cursor {
				line = selSty.Render("▸ " + text)
			} else {
				line = "  " + createSty.Render(text)
			}
		}
		b.WriteString(line + "\n")
	}
	if rows > v {
		b.WriteString(dimSty.Render(fmt.Sprintf("  %d–%d of %d", p.offset+1, end, rows)) + "\n")
	}
	b.WriteString("\n" + dimSty.Render("↑/↓ ctrl+p/n move • enter select • esc cancel"))
	return frame.Width(w).Render(b.String())
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n || n < 2 {
		return s
	}
	return string(r[:n-1]) + "…"
}

// RunPicker shows the picker on stderr and returns the result.
// A cancelled picker returns ErrCancelled.
func RunPicker(entries []Entry, query string, now time.Time) (*Picker, error) {
	p := NewPicker(entries, query, now)
	final, err := tea.NewProgram(p, tea.WithOutput(os.Stderr)).Run()
	if err != nil {
		return nil, err
	}
	return final.(*Picker), nil
}
