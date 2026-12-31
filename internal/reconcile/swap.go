package reconcile

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/Breee/wok/internal/config"
	"github.com/Breee/wok/internal/ui"
)

const (
	swapDisabledPrefix = "# wok: disabled "
	// swapMarginKiB is kept free in MemAvailable on top of the swapped-out data.
	swapMarginKiB = 512 * 1024
)

func (m *Manager) procSwapsPath() string   { return orDefault(m.procSwaps, "/proc/swaps") }
func (m *Manager) fstabFilePath() string   { return orDefault(m.fstabPath, "/etc/fstab") }
func (m *Manager) meminfoFilePath() string { return orDefault(m.meminfo, "/proc/meminfo") }

func orDefault(v, d string) string {
	if v != "" {
		return v
	}
	return d
}

// runPrivileged runs a command through the shared sudo -n runner (argv only).
func (m *Manager) runPrivileged(name string, args ...string) error {
	if m.run != nil {
		return m.run(m.context(), name, args...)
	}
	cmd := scopedCommand(m.context(), "system", name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// activeSwaps maps swap path to used KiB from /proc/swaps.
func readProcSwaps(path string) (map[string]int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read swaps: %w", err)
	}
	result := map[string]int64{}
	for i, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if i == 0 || len(fields) < 4 {
			continue
		}
		used, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse %s: invalid used size %q", path, fields[3])
		}
		result[strings.ReplaceAll(fields[0], `\040`, " ")] = used
	}
	return result, nil
}

func readMemAvailableKiB(path string) (int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read meminfo: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(line, "MemAvailable:"); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return strconv.ParseInt(fields[0], 10, 64)
			}
		}
	}
	return 0, fmt.Errorf("MemAvailable not found in %s", path)
}

func isSwapLine(line, path string) bool {
	if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
		return false
	}
	f := strings.Fields(line)
	return len(f) >= 3 && f[0] == path && f[2] == "swap"
}

// fstabEdit comments out (disable) or restores (enable) the exact swap lines
// for the given paths. All other lines are kept byte-identical. It returns the
// new content and the paths that changed.
func fstabEdit(content string, paths []string, disable bool) (string, []string) {
	lines := strings.Split(content, "\n")
	var changed []string
	for i, line := range lines {
		for _, path := range paths {
			if disable && isSwapLine(line, path) {
				lines[i] = swapDisabledPrefix + line
				changed = append(changed, path)
				break
			}
			if !disable {
				if rest, ok := strings.CutPrefix(line, swapDisabledPrefix); ok && isSwapLine(rest, path) {
					lines[i] = rest
					changed = append(changed, path)
					break
				}
			}
		}
	}
	return strings.Join(lines, "\n"), changed
}

func fstabHas(content, path string, disabled bool) bool {
	for _, line := range strings.Split(content, "\n") {
		if disabled {
			if rest, ok := strings.CutPrefix(line, swapDisabledPrefix); ok && isSwapLine(rest, path) {
				return true
			}
		} else if isSwapLine(line, path) {
			return true
		}
	}
	return false
}

func (m *Manager) swapChanges(swap *config.Swap) ([]Change, error) {
	if swap == nil || swap.Enabled == nil {
		return nil, nil
	}
	active, err := readProcSwaps(m.procSwapsPath())
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(m.fstabFilePath())
	if err != nil {
		return nil, fmt.Errorf("read fstab: %w", err)
	}
	fstab := string(data)
	var result []Change
	for _, path := range swap.SwapFiles {
		_, on := active[path]
		if !*swap.Enabled {
			if on {
				result = append(result, Change{"swapoff", path})
			}
			if swap.ManageFstab() && fstabHas(fstab, path, false) {
				result = append(result, Change{"fstab", "comment out " + path + " in " + m.fstabFilePath()})
			}
			continue
		}
		restore := swap.ManageFstab() && fstabHas(fstab, path, true)
		if restore {
			result = append(result, Change{"fstab", "restore " + path + " in " + m.fstabFilePath()})
		}
		if !on {
			if restore || fstabHas(fstab, path, false) {
				result = append(result, Change{"swapon", path})
			} else {
				result = append(result, Change{"note", path + " is not in " + m.fstabFilePath() + "; not adding an entry, swapon skipped"})
			}
		}
	}
	return result, nil
}

// NeedsSudo reports whether any change requires privileged execution.
func NeedsSudo(changes []Change) bool {
	for _, c := range changes {
		switch c.Action {
		case "swapoff", "swapon", "fstab":
			return true
		}
	}
	return false
}

func (m *Manager) applySwap(swap *config.Swap) error {
	pending, err := m.swapChanges(swap)
	if err != nil || len(pending) == 0 {
		return err
	}
	disable := !*swap.Enabled
	if disable {
		var usedKiB int64
		swapoff := false
		active, _ := readProcSwaps(m.procSwapsPath())
		for _, c := range pending {
			if c.Action == "swapoff" {
				swapoff = true
				usedKiB += active[c.Name]
			}
		}
		if swapoff {
			avail, err := readMemAvailableKiB(m.meminfoFilePath())
			if err != nil {
				return err
			}
			if usedKiB+swapMarginKiB > avail {
				return fmt.Errorf("refusing swapoff: %d MiB swapped out plus %d MiB margin exceeds %d MiB available memory", usedKiB/1024, swapMarginKiB/1024, avail/1024)
			}
		}
	}
	for _, c := range pending {
		if c.Action == "swapoff" {
			ui.Action(os.Stdout, c.Action, c.Name)
			if err := m.runPrivileged("swapoff", "--", c.Name); err != nil {
				return fmt.Errorf("swapoff %s: %w (requires sudo -v)", c.Name, err)
			}
		}
	}
	fstabChanged := false
	for _, c := range pending {
		if c.Action == "fstab" {
			ui.Action(os.Stdout, c.Action, c.Name)
			fstabChanged = true
		}
	}
	if fstabChanged {
		if err := m.rewriteFstab(swap, disable); err != nil {
			return err
		}
	}
	for _, c := range pending {
		switch c.Action {
		case "swapon":
			ui.Action(os.Stdout, c.Action, c.Name)
			if err := m.runPrivileged("swapon", "--", c.Name); err != nil {
				return fmt.Errorf("swapon %s: %w (requires sudo -v)", c.Name, err)
			}
		case "note":
			ui.Action(os.Stdout, c.Action, c.Name)
		}
	}
	return nil
}

func (m *Manager) rewriteFstab(swap *config.Swap, disable bool) error {
	fstab := m.fstabFilePath()
	data, err := os.ReadFile(fstab)
	if err != nil {
		return fmt.Errorf("read fstab: %w", err)
	}
	next, changed := fstabEdit(string(data), swap.SwapFiles, disable)
	if len(changed) == 0 {
		return nil
	}
	info, err := os.Stat(fstab)
	if err != nil {
		return err
	}
	owner := ""
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		owner = strconv.Itoa(int(st.Uid)) + ":" + strconv.Itoa(int(st.Gid))
	}
	bak := fstab + ".wok.bak"
	if _, err := os.Stat(bak); os.IsNotExist(err) {
		if err := m.runPrivileged("cp", "-p", "--", fstab, bak); err != nil {
			return fmt.Errorf("back up fstab: %w", err)
		}
	}
	tmp, err := os.CreateTemp("", "wok-fstab-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(next); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	staged := filepath.Join(filepath.Dir(fstab), ".fstab.wok.new")
	args := []string{"-m", fmt.Sprintf("%04o", info.Mode().Perm())}
	if owner != "" {
		args = append(args, "-o", strings.Split(owner, ":")[0], "-g", strings.Split(owner, ":")[1])
	}
	args = append(args, "--", tmp.Name(), staged)
	if err := m.runPrivileged("install", args...); err != nil {
		return fmt.Errorf("stage fstab: %w", err)
	}
	if err := m.runPrivileged("mv", "-f", "--", staged, fstab); err != nil {
		return fmt.Errorf("replace fstab: %w", err)
	}
	return nil
}
