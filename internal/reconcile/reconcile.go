package reconcile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/Breee/wok/internal/config"
	"github.com/Breee/wok/internal/ui"
)

type State struct {
	Scope              string   `json:"scope"`
	Tools              []string `json:"tools"`
	APTPackages        []string `json:"aptPackages,omitempty"`
	PendingTools       []string `json:"pendingTools,omitempty"`
	PendingAPTPackages []string `json:"pendingAptPackages,omitempty"`
}

type Change struct {
	Action string
	Name   string
}

type Manager struct {
	Dir   string
	State string
	ID    string
	ctx   context.Context

	// Swap inputs; empty values use /proc/swaps, /etc/fstab and /proc/meminfo.
	procSwaps, fstabPath, meminfo string
	run                           func(ctx context.Context, name string, args ...string) error
}

func New(dir string) (*Manager, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(abs))
	id := hex.EncodeToString(sum[:8])
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		base = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(base) {
		return nil, fmt.Errorf("XDG_STATE_HOME must be absolute")
	}
	return &Manager{Dir: abs, State: filepath.Join(base, "system-setup", id+".json"), ID: id}, nil
}

func (m *Manager) readState() (State, error) {
	var state State
	data, err := os.ReadFile(m.State)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("invalid state %s: %w", m.State, err)
	}
	if state.Scope != "" && state.Scope != "user" && state.Scope != "system" {
		return state, fmt.Errorf("invalid scope in state %s", m.State)
	}
	return state, nil
}

func (m *Manager) writeState(state State) error {
	sort.Strings(state.Tools)
	sort.Strings(state.APTPackages)
	sort.Strings(state.PendingTools)
	sort.Strings(state.PendingAPTPackages)
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.State), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(m.State), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), m.State)
}

func Inventory(ctx context.Context, scope string) (map[string]string, error) {
	args := []string{"--auto-update=false"}
	if scope == "user" {
		args = append(args, "--user")
	} else {
		args = append(args, "--user=false")
	}
	args = append(args, "list", "--installed", "-o", "json")
	cmd := scopedCommand(ctx, scope, "uniget", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list %s Uniget tools: %w: %s (for system scope, run sudo -v)", scope, err, strings.TrimSpace(stderr.String()))
	}
	var list []struct {
		Name    string `json:"name"`
		Version string `json:"installed_version"`
	}
	if err := json.Unmarshal(output, &list); err != nil {
		return nil, fmt.Errorf("parse Uniget inventory: %w", err)
	}
	result := make(map[string]string, len(list))
	for _, tool := range list {
		version := tool.Version
		if version == "" {
			version = "installed (version unavailable)"
		}
		result[tool.Name] = version
	}
	return result, nil
}

// aptInventory reports packages currently in dpkg's installed state. It never
// updates package indexes or changes the system.
func aptInventory(ctx context.Context) (map[string]bool, error) {
	cmd := exec.CommandContext(ctx, "dpkg-query", "-W", "-f", "${binary:Package}\t${db:Status-Status}\n")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list installed APT packages: %w", err)
	}
	installed := map[string]bool{}
	for _, line := range strings.Split(string(output), "\n") {
		name, status, ok := strings.Cut(line, "\t")
		if ok && status == "installed" {
			installed[name] = true
		}
	}
	return installed, nil
}

func changes(cfg *config.Config, state State, have map[string]bool) ([]Change, error) {
	var result []Change
	desired := map[string]bool{}
	if cfg.Tools != nil {
		if state.Scope != "" && state.Scope != cfg.Tools.Scope && len(state.Tools) > 0 {
			return nil, fmt.Errorf("cannot change Tools scope while managed tools remain; remove them first")
		}
		for _, item := range cfg.Tools.Items {
			name := item.Name
			desired[name] = true
		}
	}
	managed := map[string]bool{}
	for _, name := range state.Tools {
		managed[name] = true
		if !desired[name] {
			if have[name] {
				result = append(result, Change{"uninstall", name})
			} else {
				result = append(result, Change{"forget", name})
			}
		}
	}
	pending := map[string]bool{}
	for _, name := range state.PendingTools {
		pending[name] = true
		if !desired[name] && !managed[name] {
			// An incomplete install is not owned until its after-install hooks
			// finish. Forget its recovery state rather than uninstalling it.
			result = append(result, Change{"forget", name})
		}
	}
	for name := range desired {
		if !have[name] {
			result = append(result, Change{"install", name})
		} else if !managed[name] && pending[name] {
			result = append(result, Change{"finish install", name})
		} else if !managed[name] {
			result = append(result, Change{"adopt", name})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Action == result[j].Action {
			return result[i].Name < result[j].Name
		}
		return result[i].Action < result[j].Action
	})
	return result, nil
}

func installHooks(cfg *config.Config, kind, name string) config.InstallHooks {
	if kind == "tool" && cfg.Tools != nil {
		return cfg.Tools.HooksFor(name)
	}
	if kind == "APT package" && cfg.APTPackages != nil {
		return cfg.APTPackages.HooksFor(name)
	}
	return config.InstallHooks{}
}

func hookChanges(kind, name string, hooks config.InstallHooks, before bool) []Change {
	var changes []Change
	if before {
		for _, command := range hooks.BeforeInstall {
			changes = append(changes, Change{"run before install", kind + " " + name + ": " + command})
		}
	}
	for _, command := range hooks.AfterInstall {
		changes = append(changes, Change{"run after install", kind + " " + name + ": " + command})
	}
	return changes
}

func (m *Manager) runInstallHooks(scope, kind, name, phase string, commands []string) error {
	for _, command := range commands {
		ui.Action(os.Stdout, "run "+phase, kind+" "+name+": "+command)
		cmd := scopedCommand(m.context(), scope, "bash", "-c", command)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s for %s %s: %w", phase, kind, name, err)

		}
	}
	return nil
}

func aptChanges(cfg *config.Config, state State, installed map[string]bool) []Change {
	var result []Change
	desired := map[string]bool{}
	if cfg.APTPackages != nil {
		for _, item := range cfg.APTPackages.Packages {
			name := item.Name
			desired[name] = true
		}
	}
	for _, name := range state.APTPackages {
		if !desired[name] {
			// APT removal is forget-only: never uninstall a package or its
			// dependencies because a declaration was removed.
			result = append(result, Change{"forget apt", name})
		}
	}
	managed := map[string]bool{}
	for _, name := range state.APTPackages {
		managed[name] = true
	}
	pending := map[string]bool{}
	for _, name := range state.PendingAPTPackages {
		pending[name] = true
		if !desired[name] && !managed[name] {
			result = append(result, Change{"forget apt", name})
		}
	}
	for name := range desired {
		if !installed[name] {
			result = append(result, Change{"install apt", name})
		} else if !managed[name] && pending[name] {
			result = append(result, Change{"finish install apt", name})
		} else if !managed[name] {
			result = append(result, Change{"adopt apt", name})
		}
	}
	return result
}

func (m *Manager) inspect(cfg *config.Config) (State, []Change, string, string, error) {
	state, err := m.readState()
	if err != nil {
		return state, nil, "", "", err
	}
	scope := state.Scope
	if cfg.Tools != nil {
		scope = cfg.Tools.Scope
	}
	var toolChanges []Change
	if scope != "" {
		inventory, err := Inventory(m.context(), scope)
		if err != nil {
			return state, nil, "", "", err
		}
		have := make(map[string]bool, len(inventory))
		for name := range inventory {
			have[name] = true
		}
		toolChanges, err = changes(cfg, state, have)
		if err != nil {
			return state, nil, "", "", err
		}
	}
	if cfg.APTPackages != nil || len(state.APTPackages) > 0 {
		installed, err := aptInventory(m.context())
		if err != nil {
			return state, nil, "", "", err
		}
		toolChanges = append(toolChanges, aptChanges(cfg, state, installed)...)
		sort.Slice(toolChanges, func(i, j int) bool {
			if toolChanges[i].Action == toolChanges[j].Action {
				return toolChanges[i].Name < toolChanges[j].Name
			}
			return toolChanges[i].Action < toolChanges[j].Action
		})
	}
	before, err := readCrontabContext(m.context(), scope)
	if err != nil {
		return state, nil, "", "", err
	}
	after, err := m.crontab(before, cfg.Tools)
	if err != nil {
		return state, nil, "", "", err
	}
	return state, toolChanges, before, after, nil
}

func (m *Manager) Plan(cfg *config.Config) ([]Change, error) {
	_, pending, before, after, err := m.inspect(cfg)
	if err != nil {
		return nil, err
	}
	var changes []Change
	for _, change := range pending {
		changes = append(changes, change)
		switch change.Action {
		case "install":
			changes = append(changes, hookChanges("tool", change.Name, installHooks(cfg, "tool", change.Name), true)...)
		case "finish install":
			changes = append(changes, hookChanges("tool", change.Name, installHooks(cfg, "tool", change.Name), false)...)
		case "install apt":
			changes = append(changes, hookChanges("APT package", change.Name, installHooks(cfg, "APT package", change.Name), true)...)
		case "finish install apt":
			changes = append(changes, hookChanges("APT package", change.Name, installHooks(cfg, "APT package", change.Name), false)...)
		}
	}
	if before != after {
		changes = append(changes, Change{"update", "managed Uniget cron entries"})
	}
	swapChanges, err := m.swapChanges(cfg.Swap)
	if err != nil {
		return nil, err
	}
	return append(changes, swapChanges...), nil
}

func (m *Manager) context() context.Context {
	if m.ctx != nil {
		return m.ctx
	}
	return context.Background()
}

func (m *Manager) PlanContext(ctx context.Context, cfg *config.Config) ([]Change, error) {
	copy := *m
	copy.ctx = ctx
	return copy.Plan(cfg)
}

func (m *Manager) ApplyContext(ctx context.Context, cfg *config.Config) error {
	copy := *m
	copy.ctx = ctx
	return copy.Apply(cfg)
}

func (m *Manager) Apply(cfg *config.Config) error {
	if err := os.MkdirAll(filepath.Dir(m.State), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(m.State+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	state, pending, before, after, err := m.inspect(cfg)
	if err != nil {
		return err
	}
	if cfg.Tools != nil && len(state.Tools) == 0 {
		state.Scope = cfg.Tools.Scope
	}
	for _, change := range pending {
		ui.Action(os.Stdout, change.Action, change.Name)
		switch change.Action {
		case "forget apt":
			state.PendingAPTPackages = remove(state.PendingAPTPackages, change.Name)
			state.APTPackages = remove(state.APTPackages, change.Name)
			if err := m.writeState(state); err != nil {
				return fmt.Errorf("forget managed APT package %s: %w", change.Name, err)
			}
			continue
		case "adopt apt":
			state.APTPackages = append(remove(state.APTPackages, change.Name), change.Name)
			if err := m.writeState(state); err != nil {
				return fmt.Errorf("adopt APT package %s: %w", change.Name, err)
			}
			continue
		case "install apt", "finish install apt":
			hooks := installHooks(cfg, "APT package", change.Name)
			if change.Action == "install apt" {
				state.PendingAPTPackages = append(remove(state.PendingAPTPackages, change.Name), change.Name)
				if err := m.writeState(state); err != nil {
					return fmt.Errorf("save state before installing APT package %s: %w", change.Name, err)
				}
				if err := m.runInstallHooks("system", "APT package", change.Name, "beforeInstall", hooks.BeforeInstall); err != nil {
					return err
				}
				cmd := scopedCommand(m.context(), "system", "apt-get", "install", "-y", "--", change.Name)
				cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
				if err := cmd.Run(); err != nil {
					return fmt.Errorf("install APT package %s: %w (system packages require sudo -v)", change.Name, err)
				}
			}
			if err := m.runInstallHooks("system", "APT package", change.Name, "afterInstall", hooks.AfterInstall); err != nil {
				return err
			}
			state.PendingAPTPackages = remove(state.PendingAPTPackages, change.Name)
			state.APTPackages = append(remove(state.APTPackages, change.Name), change.Name)
			if err := m.writeState(state); err != nil {
				return fmt.Errorf("save state after installing APT package %s: %w", change.Name, err)
			}
			continue
		case "install", "finish install", "uninstall":
			if change.Action != "uninstall" {
				state.PendingTools = append(remove(state.PendingTools, change.Name), change.Name)
				if err := m.writeState(state); err != nil {
					return fmt.Errorf("save state before installing %s: %w", change.Name, err)
				}
				hooks := installHooks(cfg, "tool", change.Name)
				if change.Action == "install" {
					if err := m.runInstallHooks(state.Scope, "tool", change.Name, "beforeInstall", hooks.BeforeInstall); err != nil {
						return err
					}
				}
			}
			if change.Action != "finish install" {
				args := []string{}
				if state.Scope == "user" {
					args = append(args, "--user")
				}
				args = append(args, change.Action, change.Name)
				cmd := scopedCommand(m.context(), state.Scope, "uniget", args...)
				cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
				if err := cmd.Run(); err != nil {
					return fmt.Errorf("%s %s: %w", change.Action, change.Name, err)
				}
			}
			if change.Action != "uninstall" {
				hooks := installHooks(cfg, "tool", change.Name)
				if err := m.runInstallHooks(state.Scope, "tool", change.Name, "afterInstall", hooks.AfterInstall); err != nil {
					return err
				}
			}
		}
		state.PendingTools = remove(state.PendingTools, change.Name)
		if change.Action == "install" || change.Action == "finish install" || change.Action == "adopt" {
			state.Tools = append(remove(state.Tools, change.Name), change.Name)
		} else {
			state.Tools = remove(state.Tools, change.Name)
		}
		if err := m.writeState(state); err != nil {
			return fmt.Errorf("save state after %s %s: %w", change.Action, change.Name, err)
		}
	}
	if before != after {
		fmt.Println("update managed Uniget cron entries")
		current, err := readCrontabContext(m.context(), state.Scope)
		if err != nil {
			return err
		}
		if current != before {
			return fmt.Errorf("crontab changed during apply; rerun plan")
		}
		cmd := scopedCommand(m.context(), state.Scope, "crontab", "-")
		cmd.Stdin = strings.NewReader(after)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("write crontab: %w", err)
		}
	}
	if err := m.applySwap(cfg.Swap); err != nil {
		return err
	}
	remaining, err := m.Plan(cfg)
	if err != nil {
		return fmt.Errorf("verify applied state: %w", err)
	}
	var open []Change
	for _, c := range remaining {
		if c.Action != "note" {
			open = append(open, c)
		}
	}
	remaining = open
	if len(remaining) != 0 {
		return fmt.Errorf("apply verification: %d changes remain; review plan", len(remaining))
	}
	return nil
}

func remove(items []string, name string) []string {
	var result []string
	for _, item := range items {
		if item != name {
			result = append(result, item)
		}
	}
	return result
}

func scopedCommand(ctx context.Context, scope, name string, args ...string) *exec.Cmd {
	if scope == "system" && os.Geteuid() != 0 {
		return exec.CommandContext(ctx, "sudo", append([]string{"-n", name}, args...)...)
	}
	return exec.CommandContext(ctx, name, args...)
}

func readCrontabContext(ctx context.Context, scope string) (string, error) {
	if scope != "user" && scope != "system" {
		return "", nil
	}
	cmd := scopedCommand(ctx, scope, "crontab", "-l")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && strings.HasPrefix(stderr.String(), "no crontab for ") {
			return "", nil
		}
		return "", fmt.Errorf("read %s crontab: %w: %s (system scope requires sudo -v)", scope, err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func (m *Manager) crontab(current string, tools *config.Tools) (string, error) {
	begin := "# system-setup " + m.ID + " begin"
	end := "# system-setup " + m.ID + " end"
	lines := strings.Split(strings.TrimSuffix(current, "\n"), "\n")
	var kept []string
	inside, found := false, false
	for _, line := range lines {
		switch line {
		case begin:
			if inside || found {
				return "", fmt.Errorf("malformed managed crontab block")
			}
			inside, found = true, true
		case end:
			if !inside {
				return "", fmt.Errorf("malformed managed crontab block")
			}
			inside = false
		default:
			if !inside && (line != "" || current != "") {
				kept = append(kept, line)
			}
		}
	}
	if inside {
		return "", fmt.Errorf("malformed managed crontab block")
	}
	if tools != nil && tools.Cron.Enabled {
		path, err := exec.LookPath("uniget")
		if err != nil {
			return "", err
		}
		path, err = filepath.Abs(path)
		if err != nil || strings.ContainsAny(path, "\n\r%") {
			return "", fmt.Errorf("invalid Uniget path for cron")
		}
		quoted := "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
		user := "false"
		if tools.Scope == "user" {
			user = "true"
		}
		kept = append(kept, begin,
			tools.Cron.Upgrade+" "+quoted+" --user="+user+" upgrade --auto-update")
		if tools.Cron.SelfUpgrade != "" {
			kept = append(kept, tools.Cron.SelfUpgrade+" "+quoted+" --user="+user+" self-upgrade")
		}
		kept = append(kept, end)
	}
	if len(kept) == 0 {
		return "", nil
	}
	return strings.Join(kept, "\n") + "\n", nil
}
