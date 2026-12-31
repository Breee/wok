package reconcile

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Breee/wok/internal/config"
)

const swapsHeader = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n"

type swapEnv struct {
	m     *Manager
	dir   string
	calls []string
	// failSwapoff makes swapoff fail.
	failSwapoff bool
}

func newSwapEnv(t *testing.T, swaps, fstab, meminfo string) *swapEnv {
	t.Helper()
	dir := t.TempDir()
	e := &swapEnv{dir: dir}
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	e.m = &Manager{
		procSwaps: write("swaps", swaps),
		fstabPath: write("fstab", fstab),
		meminfo:   write("meminfo", meminfo),
	}
	e.m.run = func(ctx context.Context, name string, args ...string) error {
		e.calls = append(e.calls, name+" "+strings.Join(args, " "))
		switch name {
		case "swapoff":
			if e.failSwapoff {
				return errors.New("swapoff failed")
			}
			return os.WriteFile(e.m.procSwaps, []byte(swapsHeader), 0644)
		case "swapon":
			return os.WriteFile(e.m.procSwaps, []byte(swapsHeader+args[len(args)-1]+"\t\tfile\t\t8388604\t\t0\t\t-2\n"), 0644)
		}
		return exec.Command(name, args...).Run() // cp/install/mv run unprivileged in tests
	}
	return e
}

func boolp(b bool) *bool { return &b }

func swapCfg(enabled bool) *config.Config {
	return &config.Config{Swap: &config.Swap{Enabled: boolp(enabled), SwapFiles: []string{"/swap.img"}}}
}

const (
	activeSwaps = swapsHeader + "/swap.img\t\t\t\tfile\t\t8388604\t\t7000000\t\t-2\n"
	fstabOn     = "UUID=x / ext4 defaults 0 1\n/swap.img none swap sw 0 0\n/swap.img.bak none swap sw 0 0\n"
	memBig      = "MemTotal: 32000000 kB\nMemAvailable:   23000000 kB\n"
)

func TestSwapPlanDisable(t *testing.T) {
	e := newSwapEnv(t, activeSwaps, fstabOn, memBig)
	got, err := e.m.swapChanges(swapCfg(false).Swap)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{"swapoff", "/swap.img"}, {"fstab", "comment out /swap.img in " + e.m.fstabPath}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	if !NeedsSudo(got) {
		t.Fatal("expected sudo requirement")
	}
}

func TestSwapApplyDisableIsIdempotentAndBacksUp(t *testing.T) {
	e := newSwapEnv(t, activeSwaps, fstabOn, memBig)
	cfg := swapCfg(false)
	if err := e.m.applySwap(cfg.Swap); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(e.m.fstabPath)
	want := "UUID=x / ext4 defaults 0 1\n# wok: disabled /swap.img none swap sw 0 0\n/swap.img.bak none swap sw 0 0\n"
	if string(data) != want {
		t.Fatalf("fstab: %q", data)
	}
	bak, err := os.ReadFile(e.m.fstabPath + ".wok.bak")
	if err != nil || string(bak) != fstabOn {
		t.Fatalf("backup: %q %v", bak, err)
	}
	n := len(e.calls)
	if err := e.m.applySwap(cfg.Swap); err != nil || len(e.calls) != n {
		t.Fatalf("second apply changed things: %v %v", err, e.calls[n:])
	}
	if ch, _ := e.m.swapChanges(cfg.Swap); len(ch) != 0 {
		t.Fatalf("plan not empty: %#v", ch)
	}
}

func TestSwapRefusesWhenMemoryInsufficient(t *testing.T) {
	e := newSwapEnv(t, activeSwaps, fstabOn, "MemAvailable: 1000000 kB\n")
	err := e.m.applySwap(swapCfg(false).Swap)
	if err == nil || !strings.Contains(err.Error(), "refusing swapoff") || len(e.calls) != 0 {
		t.Fatalf("err=%v calls=%v", err, e.calls)
	}
}

func TestSwapoffFailureLeavesFstabUntouched(t *testing.T) {
	e := newSwapEnv(t, activeSwaps, fstabOn, memBig)
	e.failSwapoff = true
	if err := e.m.applySwap(swapCfg(false).Swap); err == nil {
		t.Fatal("expected error")
	}
	data, _ := os.ReadFile(e.m.fstabPath)
	if string(data) != fstabOn {
		t.Fatalf("fstab modified: %q", data)
	}
}

func TestSwapEnableRestoresAndSwapsOn(t *testing.T) {
	disabled := "UUID=x / ext4 defaults 0 1\n# wok: disabled /swap.img none swap sw 0 0\n"
	e := newSwapEnv(t, swapsHeader, disabled, memBig)
	cfg := swapCfg(true)
	if err := e.m.applySwap(cfg.Swap); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(e.m.fstabPath)
	if string(data) != "UUID=x / ext4 defaults 0 1\n/swap.img none swap sw 0 0\n" {
		t.Fatalf("fstab: %q", data)
	}
	if last := e.calls[len(e.calls)-1]; last != "swapon -- /swap.img" {
		t.Fatalf("calls: %v", e.calls)
	}
	n := len(e.calls)
	if err := e.m.applySwap(cfg.Swap); err != nil || len(e.calls) != n {
		t.Fatalf("not idempotent: %v", err)
	}
}

func TestSwapEnableDoesNotInventFstabEntry(t *testing.T) {
	e := newSwapEnv(t, swapsHeader, "UUID=x / ext4 defaults 0 1\n", memBig)
	ch, err := e.m.swapChanges(swapCfg(true).Swap)
	if err != nil || len(ch) != 1 || ch[0].Action != "note" {
		t.Fatalf("%#v %v", ch, err)
	}
	if err := e.m.applySwap(swapCfg(true).Swap); err != nil || len(e.calls) != 0 {
		t.Fatalf("%v %v", err, e.calls)
	}
}

func TestFstabEditExactMatching(t *testing.T) {
	in := "# comment\n/swap.img.bak none swap sw 0 0\n/swap.img none swap sw 0 0\n/swap.img /mnt ext4 defaults 0 0\n\n  # /swap.img none swap sw 0 0"
	out, changed := fstabEdit(in, []string{"/swap.img"}, true)
	want := "# comment\n/swap.img.bak none swap sw 0 0\n# wok: disabled /swap.img none swap sw 0 0\n/swap.img /mnt ext4 defaults 0 0\n\n  # /swap.img none swap sw 0 0"
	if out != want || !reflect.DeepEqual(changed, []string{"/swap.img"}) {
		t.Fatalf("%q %v", out, changed)
	}
	back, changed := fstabEdit(out, []string{"/swap.img"}, false)
	if back != in || len(changed) != 1 {
		t.Fatalf("%q", back)
	}
}

func TestSwapMissingProcFilesError(t *testing.T) {
	e := newSwapEnv(t, swapsHeader, fstabOn, memBig)
	e.m.procSwaps = filepath.Join(e.dir, "nope")
	if _, err := e.m.swapChanges(swapCfg(false).Swap); err == nil {
		t.Fatal("expected error")
	}
}
