package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/Breee/system-setup/internal/config"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var resourceViews = []string{"overview", "tools", "shell", "aliases", "vault", "secrets", "changes", "activity"}

type resourceRow struct {
	cells  []string
	detail string
	source string
}

type resourceResult struct {
	generation int
	cfg        *config.Config
	rows       []resourceRow
	err        error
}

type activityEntry struct{ when, action, result string }
type actionResult struct {
	action string
	err    error
}

type tuiModel struct {
	ctx                         context.Context
	dir, view                   string
	binary                      string
	load                        func() (*config.Config, error)
	cfg                         *config.Config
	rows                        []resourceRow
	activities                  []activityEntry
	width, height, cursor       int
	generation                  int
	busy                        bool
	cancel                      context.CancelFunc
	filter, input, mode, status string
	detail                      string
	detailScroll                int
	confirm                     []string
	form                        []string
	field                       int
}

func runTUI(cmd *cobra.Command, dir, view string, load func() (*config.Config, error)) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return fmt.Errorf("wok tui requires an interactive terminal; use validate, plan, or vault list in scripts")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM)
	defer stop()
	model := &tuiModel{ctx: ctx, dir: dir, view: view, binary: binary, load: load,
		width: 80, height: 24, status: "Loading configuration..."}
	defer func() {
		if model.cancel != nil {
			model.cancel()
		}
	}()
	_, err = tea.NewProgram(model, tea.WithContext(ctx)).Run()
	return err
}

func (m *tuiModel) Init() tea.Cmd { return m.refresh() }

func (m *tuiModel) refresh() tea.Cmd {
	if m.cancel != nil {
		m.cancel()
	}
	m.generation++
	generation, view, dir, load := m.generation, m.view, m.dir, m.load
	ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
	m.cancel = cancel
	m.busy = true
	m.status = "Inspecting " + view + "..."
	return func() tea.Msg {
		defer cancel()
		cfg, err := load()
		if err != nil {
			return resourceResult{generation: generation, err: err}
		}
		rows, err := inspectResources(ctx, dir, view, cfg)
		return resourceResult{generation: generation, cfg: cfg, rows: rows, err: err}
	}
}

func (m *tuiModel) selectView(view string) tea.Cmd {
	for _, name := range resourceViews {
		if view == name {
			m.view, m.filter, m.input, m.mode, m.detail = view, "", "", "", ""
			m.cursor = 0
			m.rows = nil
			if view == "activity" {
				if m.cancel != nil {
					m.cancel()
				}
				m.generation++
				m.busy = false
				m.status = "Activity contains action results, never secret values."
				return nil
			}
			return m.refresh()
		}
	}
	m.status = "Unknown resource: " + view
	return nil
}

func (m *tuiModel) visibleRows() []resourceRow {
	rows := m.rows
	if m.view == "activity" {
		rows = nil
		for i := len(m.activities) - 1; i >= 0; i-- {
			entry := m.activities[i]
			rows = append(rows, resourceRow{cells: []string{entry.when, entry.action, entry.result}})
		}
	}
	var result []resourceRow
	for _, row := range rows {
		if strings.Contains(strings.ToLower(strings.Join(row.cells, " ")), strings.ToLower(m.filter)) {
			result = append(result, row)
		}
	}
	return result
}

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case resourceResult:
		if msg.generation != m.generation {
			return m, nil
		}
		m.busy, m.cfg, m.rows = false, msg.cfg, msg.rows
		m.status = fmt.Sprintf("%d resources. ? help; Tab views.", len(m.rows))
		if msg.err != nil {
			m.status = "Error: " + msg.err.Error()
		}
		m.cursor = min(m.cursor, max(0, len(m.visibleRows())-1))
	case actionResult:
		result := "Finished; refreshed state below."
		if msg.err != nil {
			result = "Failed: " + msg.err.Error()
		}
		m.activities = append(m.activities, activityEntry{time.Now().Format("15:04:05"), msg.action, result})
		if len(m.activities) > 200 {
			m.activities = m.activities[len(m.activities)-200:]
		}
		m.detail = msg.action + "\n" + result + "\n\nEsc closes; Activity retains the result."
		m.detailScroll = 0
		return m, m.refresh()
	case tea.KeyPressMsg:
		key := msg.String()
		if m.mode == "confirm" {
			if key == "y" {
				args := m.confirm
				m.mode, m.confirm = "", nil
				return m, m.execute(args)
			}
			if key == "n" || key == "esc" || key == "ctrl+c" || key == "q" {
				m.mode, m.confirm, m.detail = "", nil, ""
				m.status = "Cancelled."
			}
			return m, nil
		}
		if m.mode == "insert" || m.mode == "migrate" || m.mode == "hardware" {
			return m, m.updateForm(msg)
		}
		if m.mode == "filter" || m.mode == "selector" {
			switch key {
			case "esc", "ctrl+c":
				m.mode, m.input = "", ""
			case "enter":
				mode, value := m.mode, m.input
				m.mode, m.input = "", ""
				if mode == "selector" {
					return m, m.selectView(strings.ToLower(strings.TrimSpace(value)))
				}
				m.filter, m.cursor = value, 0
			case "backspace":
				m.input = dropLastRune(m.input)
			default:
				if printable(msg) {
					m.input += msg.Text
				}
			}
			return m, nil
		}
		if m.detail != "" {
			switch key {
			case "esc", "q", "enter", "ctrl+c":
				m.detail = ""
			case "j", "down":
				m.detailScroll++
			case "k", "up":
				m.detailScroll = max(0, m.detailScroll-1)
			}
			return m, nil
		}
		switch key {
		case "ctrl+c":
			if m.busy {
				m.cancel()
				m.generation++
				m.busy = false
				m.status = "Inspection cancelled; r retries."
				return m, nil
			}
			return m, tea.Quit
		case "q", "esc":
			if m.filter != "" {
				m.filter, m.cursor = "", 0
				return m, nil
			}
			if m.view != "overview" {
				return m, m.selectView("overview")
			}
			return m, tea.Quit
		case "tab", "shift+tab":
			for i, view := range resourceViews {
				if view == m.view {
					offset := 1
					if key == "shift+tab" {
						offset = len(resourceViews) - 1
					}
					return m, m.selectView(resourceViews[(i+offset)%len(resourceViews)])
				}
			}
		case "j", "down":
			m.cursor = min(m.cursor+1, max(0, len(m.visibleRows())-1))
		case "k", "up":
			m.cursor = max(0, m.cursor-1)
		case "pgdown":
			m.cursor = min(m.cursor+max(1, m.height-8), max(0, len(m.visibleRows())-1))
		case "pgup":
			m.cursor = max(0, m.cursor-max(1, m.height-8))
		case "r":
			return m, m.refresh()
		case "/":
			m.mode, m.input = "filter", m.filter
		case ":":
			m.mode, m.input = "selector", ""
		case "?":
			m.detail = m.help()
			m.detailScroll = 0
		case "enter":
			rows := m.visibleRows()
			if len(rows) > 0 {
				row := rows[m.cursor]
				if m.view == "overview" {
					if row.cells[0] == "APT packages" {
						return m, m.selectView("changes")
					}
					return m, m.selectView(strings.ToLower(row.cells[0]))
				}
				m.detail = strings.Join(row.cells, "\n") + "\n\n" + row.detail
				m.detailScroll = 0
			}
		case "e":
			rows := m.visibleRows()
			if len(rows) == 0 || rows[m.cursor].source == "" {
				m.status = "Select a resource with an owning YAML file first."
			} else {
				return m, m.execute([]string{"edit", rows[m.cursor].source})
			}
		case "S":
			return m, m.executeProcess("sudo -v", exec.CommandContext(m.ctx, "sudo", "-v"))
		default:
			return m, m.action(key)
		}
	}
	return m, nil
}

func (m *tuiModel) action(key string) tea.Cmd {
	if m.cfg == nil {
		m.status = "Fix configuration and refresh first."
		return nil
	}
	switch m.view {
	case "tools":
		if key == "p" || key == "a" {
			return m.selectView("changes")
		}
	case "changes":
		if key == "a" && !m.busy && !strings.HasPrefix(m.status, "Error:") {
			m.confirm = []string{"apply"}
			m.mode = "confirm"
			m.detail = "Apply the current tool, APT package, and cron declarations?\nInstall/adopt declared tools and APT packages; REMOVE formerly managed tools.\nUndeclared APT packages are forgotten, never uninstalled.\nCron upgrades all installed tools in its scope, including unmanaged tools.\n\n[y] apply  [n/Esc] cancel"
		}
	case "shell":
		if key == "s" {
			m.detail = "Run in your parent Bash shell (saving YAML does not activate it):\n\n" +
				"eval \"$(" + quote(m.binary) + " --config " + quote(m.dir) + " shell init bash)\"\n\nWOK never edits .bashrc automatically."
			m.detailScroll = 0
		}
	case "vault":
		switch key {
		case "b":
			return m.selectView("secrets")
		case "u":
			return m.execute([]string{"vault", "ensure"})
		case "d":
			return m.execute([]string{"vault", "doctor"})
		case "l", "I":
			action := "lock"
			if key == "I" {
				action = "init"
			}
			m.confirm, m.mode = []string{"vault", action}, "confirm"
			m.detail = "Confirm vault " + action + "?\nExisting encrypted data will not be replaced.\n\n[y] confirm  [n/Esc] cancel"
		case "p":
			return m.execute([]string{"vault", "policy", "plan"})
		case "a":
			m.confirm, m.mode = []string{"vault", "policy", "apply"}, "confirm"
			m.detail = "Apply declared Access settings?\nRecipients are alternative decryption routes, not combined factors.\nExisting ciphertext is NEVER silently re-encrypted.\nChanged existing policies require explicit migration.\n\n[y] apply  [n/Esc] cancel"
		case "n":
			return m.execute([]string{"vault", "identity", "create"})
		case "h":
			m.mode, m.form, m.field = "hardware", []string{"", ""}, 0
		}
	case "secrets":
		switch key {
		case "n", "m":
			m.mode, m.form, m.field = "insert", []string{"reader", "", "software"}, 0
			if key == "m" {
				m.mode, m.form = "migrate", []string{"", "reader", "", "software"}
				if rows := m.visibleRows(); len(rows) > 0 {
					m.form[0] = rows[m.cursor].cells[0]
				}
			}
		case "v", "c":
			if rows := m.visibleRows(); len(rows) > 0 {
				args := []string{"vault", "passage", "show"}
				if key == "c" {
					args = append(args, "--clip")
				}
				return m.execute(append(args, "--", rows[m.cursor].cells[0]))
			}
		}
	}
	return nil
}

func (m *tuiModel) updateForm(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.mode, m.form = "", nil
		m.status = "Cancelled."
	case "tab", "down":
		m.field = (m.field + 1) % len(m.form)
	case "shift+tab", "up":
		m.field = (m.field + len(m.form) - 1) % len(m.form)
	case "backspace":
		m.form[m.field] = dropLastRune(m.form[m.field])
	case "enter":
		for _, value := range m.form {
			if strings.TrimSpace(value) == "" {
				m.status = "All fields are required; Esc cancels."
				return nil
			}
		}
		mode, fields := m.mode, m.form
		m.mode, m.form = "", nil
		var args []string
		switch mode {
		case "hardware":
			args = []string{"vault", "identity", "register-yubikey", fields[0], "--recipient", fields[1]}
		case "insert":
			args = []string{"vault", "secret", "insert", fields[1], "--collection", fields[0], "--protection", fields[2]}
		case "migrate":
			args = []string{"vault", "secret", "migrate", fields[0], fields[2], "--collection", fields[1], "--protection", fields[3]}
		}
		m.confirm, m.mode = args, "confirm"
		m.detail = "Confirm " + mode + "?\n" + strings.Join(fields, "\n") +
			"\n\nPasswords/PINs are entered only in the delegated terminal.\nMigration retains the source and verifies the copy.\n\n[y] continue  [n/Esc] cancel"
	default:
		if printable(msg) {
			m.form[m.field] += msg.Text
		}
	}
	return nil
}

func (m *tuiModel) execute(args []string) tea.Cmd {
	process := exec.CommandContext(m.ctx, m.binary, append([]string{"--config", m.dir}, args...)...)
	return m.executeProcess(strings.Join(args, " "), process)
}

func (m *tuiModel) executeProcess(action string, process *exec.Cmd) tea.Cmd {
	if m.cancel != nil {
		m.cancel()
	}
	m.generation++
	m.busy = false
	wrapper := &terminalAction{ctx: m.ctx, cmd: process}
	return tea.Exec(wrapper, func(err error) tea.Msg { return actionResult{action: action, err: err} })
}

func (m *tuiModel) help() string {
	return "WOK / " + m.view + "\n\n" +
		"Tab/Shift-Tab  cycle resource views\n:              select overview/tools/shell/aliases/vault/secrets/changes/activity\n" +
		"j/k or arrows  select   Enter details   / filter   r refresh\n" +
		"e              edit owning YAML (validate, then explicitly save; never auto-apply)\n" +
		"Esc/q          close/back; quit at Overview   Ctrl-C cancel inspection/exit\n\n" +
		m.shortcuts() + "\n\nVault setup: I initialize, u unlock, n software identity, h import YubiKey.\n" +
		"No hardware is provisioned. h imports an exported identity and proves its association.\n" +
		"Then e edits public recipient collections in Vault YAML; p previews Access; a applies.\n" +
		"Access: recipients are alternatives. Software recovery bypasses a hardware requirement.\n" +
		"Mount detection checks filesystem type, not encrypted-source identity.\n" +
		"Hybrid PQ is not native PQ hardware; device + PIN can bypass touch against a quantum attacker.\n" +
		"Re-encryption cannot secure old ciphertext already copied elsewhere."
}

func (m *tuiModel) shortcuts() string {
	switch m.view {
	case "tools":
		return "p preview changes   e edit declaration   S authorize sudo"
	case "shell":
		return "s show parent-shell initialization   e edit declaration"
	case "aliases":
		return "e edit owning aliases YAML"
	case "vault":
		return "u unlock  l lock  I init  n identity  h YubiKey  b secrets  p Access preview  a Access apply  d doctor"
	case "secrets":
		return "n add  m verified migration copy  v reveal  c clipboard"
	case "changes":
		return "a apply displayed tool/cron changes (confirm)   S authorize sudo"
	default:
		return "Enter open/details   Tab views   : selector   / filter   ? help   q back/quit"
	}
}

func (m *tuiModel) View() tea.View {
	width, height := max(1, m.width), max(3, m.height)
	title := "WOK / " + strings.ToUpper(m.view)
	if m.busy {
		title += " [loading]"
	}
	if m.height < 6 {
		lines := []string{title, safeText(m.status), "Tab : / ? q"}
		if m.mode == "confirm" {
			lines[1], lines[2] = "Confirm action?", "y yes / Esc no"
		}
		for i := range lines {
			lines[i] = ansi.Truncate(lines[i], width, "")
		}
		view := tea.NewView(strings.Join(lines[:min(len(lines), max(1, m.height))], "\n"))
		view.AltScreen = true
		view.WindowTitle = title
		return view
	}
	style := lipgloss.NewStyle()
	if os.Getenv("NO_COLOR") == "" {
		style = style.Bold(true).Foreground(lipgloss.Color("#45dcca"))
	}
	lines := []string{style.Render(ansi.Truncate(title+"  "+safeText(m.dir), width, ""))}
	if width >= 55 {
		lines = append(lines, ansi.Truncate(strings.Join(resourceViews, "  "), width, ""))
	}
	bodyHeight := max(1, height-len(lines)-3)
	var body []string
	switch {
	case m.mode == "insert" || m.mode == "migrate" || m.mode == "hardware":
		labels := map[string][]string{
			"insert":   {"Collection", "Name within collection", "Protection (software/yubikey)"},
			"migrate":  {"Source entry", "Destination collection", "Destination name", "Protection (software/yubikey)"},
			"hardware": {"Exported identity file", "Hybrid PQ public recipient"},
		}[m.mode]
		body = append(body, strings.ToUpper(m.mode)+"  Tab fields / Enter review / Esc cancel")
		for i, label := range labels {
			marker := "  "
			if i == m.field {
				marker = "> "
			}
			body = append(body, marker+label+": "+safeText(m.form[i]))
		}
		if m.field+1 >= bodyHeight {
			body = body[m.field+2-bodyHeight:]
		}
	case m.detail != "":
		details := strings.Split(lipgloss.NewStyle().Width(width).Render(safeText(m.detail)), "\n")
		start := min(m.detailScroll, max(0, len(details)-bodyHeight))
		body = details[start:min(len(details), start+bodyHeight)]
	default:
		rows := m.visibleRows()
		headers := resourceHeaders(m.view)
		body = append(body, formatCells(headers, width, false))
		count := max(1, bodyHeight-1)
		start := min(max(0, m.cursor-count+1), max(0, len(rows)-count))
		for i := start; i < min(len(rows), start+count); i++ {
			body = append(body, formatCells(rows[i].cells, width, i == m.cursor))
		}
		if len(rows) == 0 {
			empty := "No entries."
			if m.view == "secrets" {
				empty = "No secrets yet. Vault: u unlock, n set up a collection; here n adds an entry."
			}
			if strings.HasPrefix(m.status, "Error:") {
				empty = "Unavailable. See error below; r retries."
			}
			body = append(body, empty)
		}
	}
	for _, line := range body[:min(len(body), bodyHeight)] {
		lines = append(lines, ansi.Truncate(line, width, ""))
	}
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	footer := m.shortcuts()
	if m.mode == "filter" {
		footer = "/" + safeText(m.input) + "  Enter apply / Esc cancel"
	}
	if m.mode == "selector" {
		footer = ":" + safeText(m.input) + "  Enter open / Esc cancel"
	}
	if m.mode == "confirm" {
		footer = "y confirm / Esc cancel"
	}
	lines = append(lines, ansi.Truncate(footer, width, ""), ansi.Truncate(safeText(m.status), width, ""),
		ansi.Truncate("Tab views  : select  / filter  ? help  q back/quit", width, ""))
	view := tea.NewView(strings.Join(lines[:min(len(lines), height)], "\n"))
	view.AltScreen = true
	view.WindowTitle = title
	return view
}

func formatCells(cells []string, width int, selected bool) string {
	marker := "  "
	if selected {
		marker = "> "
	}
	if len(cells) == 0 {
		return marker
	}
	usable := max(1, width-2-(len(cells)-1)*2)
	column := max(1, usable/len(cells))
	parts := make([]string, len(cells))
	for i, cell := range cells {
		cell = strings.ReplaceAll(strings.ReplaceAll(safeText(cell), "\n", "\\n"), "\t", " ")
		parts[i] = lipgloss.NewStyle().Width(column).MaxWidth(column).Render(ansi.Truncate(cell, column, ""))
	}
	return marker + strings.Join(parts, "  ")
}

func safeText(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return ' '
	}, ansi.Strip(value))
}

func printable(msg tea.KeyPressMsg) bool {
	return msg.Text != "" && strings.IndexFunc(msg.Text, unicode.IsControl) < 0
}

func dropLastRune(value string) string {
	runes := []rune(value)
	return string(runes[:max(0, len(runes)-1)])
}
