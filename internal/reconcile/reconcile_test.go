package reconcile

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Breee/wok/internal/config"
)

func TestInventoryReadsInstalledVersionInSelectedScope(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  *--user=false*) printf '[{"name":"global","installed_version":"1.2","available_version":"9.9"},{"name":"both","installed_version":"system"}]' ;;
  *) printf '[{"name":"both","installed_version":"user"}]' ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "uniget"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$SUDO_LOG\"\nshift\nexec \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	log := filepath.Join(dir, "sudo.log")
	t.Setenv("SUDO_LOG", log)
	inventory, err := Inventory(context.Background(), "user")
	if err != nil {
		t.Fatal(err)
	}
	if inventory["both"] != "user" || len(inventory) != 1 {
		t.Fatalf("incorrect inventory: %#v", inventory)
	}
	inventory, err = Inventory(context.Background(), "system")
	if err != nil || inventory["both"] != "system" || inventory["global"] != "1.2" {
		t.Fatalf("system inventory: %#v, %v", inventory, err)
	}
	if os.Geteuid() != 0 {
		data, err := os.ReadFile(log)
		if err != nil || !strings.Contains(string(data), "-n uniget") {
			t.Fatalf("system inventory did not use sudo: %s, %v", data, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Inventory(ctx, "user"); err == nil {
		t.Fatal("cancelled inventory must return an error")
	}
}

func TestSystemScopeUsesPrivilegedInventoryAndRootCrontab(t *testing.T) {
	dir := t.TempDir()
	scripts := map[string]string{
		"sudo":    "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TEST_SYSTEM/log\"\nshift\nexec \"$@\"\n",
		"uniget":  "#!/bin/sh\nprintf '[{\"name\":\"existing\",\"installed_version\":\"1.0\"}]'\n",
		"crontab": "#!/bin/sh\ncase \"$1\" in -l) cat \"$TEST_SYSTEM/cron\";; -) cat > \"$TEST_SYSTEM/cron\";; *) exit 2;; esac\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("TEST_SYSTEM", dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	if err := os.WriteFile(filepath.Join(dir, "cron"), []byte("# unrelated root job\n"), 0600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Tools: &config.Tools{Scope: "system", Items: []config.Tool{{Name: "existing"}},
		Cron: config.Cron{Enabled: true, Upgrade: "30 0 * * *"}}}
	plan, err := manager.Plan(cfg)
	if err != nil || len(plan) != 2 || plan[0].Action != "adopt" {
		t.Fatalf("plan: %#v %v", plan, err)
	}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	cron, err := os.ReadFile(filepath.Join(dir, "cron"))
	if err != nil || !strings.Contains(string(cron), "--user=false upgrade") || !strings.Contains(string(cron), "# unrelated root job") {
		t.Fatalf("wrong root cron: %s %v", cron, err)
	}
	if os.Geteuid() != 0 {
		log, err := os.ReadFile(filepath.Join(dir, "log"))
		if err != nil {
			t.Fatal(err)
		}
		for _, command := range []string{"-n uniget", "-n crontab -l", "-n crontab -\n"} {
			if !strings.Contains(string(log), command) {
				t.Fatalf("sudo not used for %s: %s", command, log)
			}
		}
	}
	plan, err = manager.Plan(cfg)
	if err != nil || len(plan) != 0 {
		t.Fatalf("applied root state did not converge: %#v %v", plan, err)
	}
}

func TestAPTPackagesAreAdoptedAndForgottenWithoutRemoval(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "apt.log")
	scripts := map[string]string{
		"dpkg-query": "#!/bin/sh\ncat \"$TEST_APT_LOG.inventory\"\n",
		"apt-get":    "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TEST_APT_LOG\"\nprintf '%s\\tinstalled\\n' \"$4\" >> \"$TEST_APT_LOG.inventory\"\n",
		"sudo":       "#!/bin/sh\nshift\nexec \"$@\"\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TEST_APT_LOG", log)
	if err := os.WriteFile(log+".inventory", []byte("alpha\tinstalled\nbeta\tinstalled\nother\tnot-installed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	manager, err := New(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{APTPackages: &config.APTPackages{Packages: []config.Tool{{Name: "alpha"}, {Name: "gamma"}}}}
	state := State{APTPackages: []string{"beta"}}
	if err := manager.writeState(state); err != nil {
		t.Fatal(err)
	}
	changes, err := manager.Plan(cfg)
	want := []Change{{"adopt apt", "alpha"}, {"forget apt", "beta"}, {"install apt", "gamma"}}
	if err != nil || !reflect.DeepEqual(changes, want) {
		t.Fatalf("APT plan: %#v, %v", changes, err)
	}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil || string(data) != "install -y -- gamma\n" {
		t.Fatalf("unexpected APT operation: %q, %v", data, err)
	}
	state, err = manager.readState()
	if err != nil || !reflect.DeepEqual(state.APTPackages, []string{"alpha", "gamma"}) {
		t.Fatalf("unexpected APT state: %#v, %v", state, err)
	}
	cfg.APTPackages.Packages = nil
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(log)
	if err != nil || string(data) != "install -y -- gamma\n" {
		t.Fatalf("forgetting packages invoked APT: %q, %v", data, err)
	}
	state, err = manager.readState()
	if err != nil || len(state.APTPackages) != 0 {
		t.Fatalf("forgotten packages remain managed: %#v, %v", state, err)
	}
}

func TestInstallHooksRunInOrderAndResumeAfterFailure(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{
		"sudo": "#!/bin/sh\nshift\nexec \"$@\"\n",
		"uniget": `#!/bin/sh
while [ "${1#--}" != "$1" ]; do shift; done
case "$1" in
  list) cat "$TEST_HOOK_INVENTORY" ;;
  install) printf 'uniget %s\n' "$*" >> "$TEST_HOOK_LOG"; printf '[{"name":"tool"}]' > "$TEST_HOOK_INVENTORY" ;;
esac
`,
		"hook-probe": "#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$TEST_HOOK_LOG\"\n",
		"apt-get":    "#!/bin/sh\nprintf 'apt-get %s\\n' \"$*\" >> \"$TEST_HOOK_LOG\"\nprintf 'package\\tinstalled\\n' > \"$TEST_APT_INVENTORY\"\n",
		"dpkg-query": "#!/bin/sh\ncat \"$TEST_APT_INVENTORY\"\n",
		"crontab":    "#!/bin/sh\nif [ \"$1\" = -l ]; then exit 0; fi\ncat >/dev/null\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TEST_HOOK_LOG", filepath.Join(dir, "operations"))
	t.Setenv("TEST_HOOK_INVENTORY", filepath.Join(dir, "tools.json"))
	t.Setenv("TEST_APT_INVENTORY", filepath.Join(dir, "packages"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	for path, content := range map[string]string{filepath.Join(dir, "tools.json"): "[]", filepath.Join(dir, "packages"): ""} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manager, err := New(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	hook := func(phase, value string) string {
		return "hook-probe '" + phase + " " + value + "'"
	}
	cfg := &config.Config{
		Tools: &config.Tools{Scope: "system", Items: []config.Tool{{Name: "tool"}}, Hooks: map[string]config.InstallHooks{
			"tool": {BeforeInstall: []string{hook("tool-before", "one")}, AfterInstall: []string{hook("tool-after", "two")}},
		}},
		APTPackages: &config.APTPackages{Packages: []config.Tool{{Name: "package"}}, Hooks: map[string]config.InstallHooks{
			"package": {BeforeInstall: []string{hook("apt-before", "one")}, AfterInstall: []string{hook("apt-after", "two")}},
		}},
	}
	plan, err := manager.Plan(cfg)
	if err != nil || len(plan) != 6 {
		t.Fatalf("hook plan: %#v, %v", plan, err)
	}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "operations"))
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"apt-before one", "apt-get install -y -- package", "apt-after two", "tool-before one", "uniget install tool", "tool-after two"} {
		if !strings.Contains(string(data), phase) {
			t.Fatalf("missing %q in operations:\n%s", phase, data)
		}
	}
	if strings.Index(string(data), "apt-before") > strings.Index(string(data), "apt-get install") || strings.Index(string(data), "apt-get install") > strings.Index(string(data), "apt-after") || strings.Index(string(data), "tool-before") > strings.Index(string(data), "uniget install") || strings.Index(string(data), "uniget install") > strings.Index(string(data), "tool-after") {
		t.Fatalf("wrong operation order:\n%s", data)
	}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(dir, "operations"))
	if err != nil || !strings.HasSuffix(string(second), string(data)) || strings.Count(string(second), "uniget install tool\n") != 1 || strings.Count(string(second), "tool-after two\n") != 1 || strings.Count(string(second), "apt-after two\n") != 1 {
		t.Fatalf("converged apply repeated installs or hooks:\n%s, %v", second, err)
	}

	if err := os.WriteFile(filepath.Join(dir, "tools.json"), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	state := State{Scope: "system"}
	if err := manager.writeState(state); err != nil {
		t.Fatal(err)
	}
	cfg.APTPackages = nil
	cfg.Tools.Hooks["tool"] = config.InstallHooks{AfterInstall: []string{"exit 23", hook("tool-after", "resumed")}}
	err = manager.Apply(cfg)
	if err == nil || !strings.Contains(err.Error(), "afterInstall for tool tool") {
		t.Fatalf("expected post-install failure, got %v", err)
	}
	plan, err = manager.Plan(cfg)
	if err != nil || len(plan) != 3 || plan[0].Action != "finish install" || plan[1].Action != "run after install" {
		t.Fatalf("resume plan: %#v, %v", plan, err)
	}
	cfg.Tools.Hooks["tool"] = config.InstallHooks{AfterInstall: []string{hook("tool-after", "resumed")}}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	resumed, err := os.ReadFile(filepath.Join(dir, "operations"))
	if err != nil || strings.Count(string(resumed), "uniget install tool\n") != 2 || strings.Count(string(resumed), "tool-before one\n") != 1 || strings.Count(string(resumed), "tool-after resumed\n") != 1 {
		t.Fatalf("resume repeated the wrong operations:\n%s, %v", resumed, err)
	}
	state, err = manager.readState()
	if err != nil || len(state.PendingTools) != 0 || !reflect.DeepEqual(state.Tools, []string{"tool"}) {
		t.Fatalf("install did not finish cleanly: %#v, %v", state, err)
	}
}

func TestAPTHooksResumeAfterFailure(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{
		"sudo":       "#!/bin/sh\nshift\nexec \"$@\"\n",
		"dpkg-query": "#!/bin/sh\ncat \"$TEST_APT_INVENTORY\"\n",
		"apt-get":    "#!/bin/sh\nprintf 'install %s\n' \"$4\" >> \"$TEST_APT_LOG\"\nprintf 'package\\tinstalled\\n' > \"$TEST_APT_INVENTORY\"\n",
		"hook-probe": "#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$TEST_APT_LOG\"\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TEST_APT_INVENTORY", filepath.Join(dir, "inventory"))
	t.Setenv("TEST_APT_LOG", filepath.Join(dir, "operations"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	if err := os.WriteFile(filepath.Join(dir, "inventory"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{APTPackages: &config.APTPackages{Packages: []config.Tool{{Name: "package"}}, Hooks: map[string]config.InstallHooks{
		"package": {BeforeInstall: []string{"hook-probe before"}, AfterInstall: []string{"exit 23", "hook-probe after"}},
	}}}
	if err := manager.Apply(cfg); err == nil || !strings.Contains(err.Error(), "afterInstall for APT package package") {
		t.Fatalf("expected after-install failure, got %v", err)
	}
	plan, err := manager.Plan(cfg)
	if err != nil || len(plan) != 3 || plan[0].Action != "finish install apt" || plan[1].Action != "run after install" {
		t.Fatalf("APT resume plan: %#v, %v", plan, err)
	}
	cfg.APTPackages.Hooks["package"] = config.InstallHooks{AfterInstall: []string{"hook-probe after"}}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "operations"))
	if err != nil || string(data) != "before\ninstall package\nafter\n" {
		t.Fatalf("APT resume ran wrong operations: %q, %v", data, err)
	}
	state, err := manager.readState()
	if err != nil || len(state.PendingAPTPackages) != 0 || !reflect.DeepEqual(state.APTPackages, []string{"package"}) {
		t.Fatalf("APT install did not finish cleanly: %#v, %v", state, err)
	}
}

func TestChangesForgetsUndeclaredPendingInstalls(t *testing.T) {
	cfg := &config.Config{Tools: &config.Tools{Scope: "system"}}
	got, err := changes(cfg, State{Scope: "system", PendingTools: []string{"tool"}}, map[string]bool{"tool": true})
	if err != nil || !reflect.DeepEqual(got, []Change{{"forget", "tool"}}) {
		t.Fatalf("undeclared pending tool: %#v, %v", got, err)
	}
	got = aptChanges(&config.Config{}, State{PendingAPTPackages: []string{"package"}}, map[string]bool{"package": true})
	if !reflect.DeepEqual(got, []Change{{"forget apt", "package"}}) {
		t.Fatalf("undeclared pending APT package: %#v", got)
	}
}

func TestChangesReconcilesOnlyManagedTools(t *testing.T) {
	cfg := &config.Config{Tools: &config.Tools{Scope: "user", Items: []config.Tool{{Name: "installed"}, {Name: "missing"}}}}
	state := State{Scope: "user", Tools: []string{"removed", "missing"}}
	got, err := changes(cfg, state, map[string]bool{"installed": true, "removed": true, "unmanaged": true})
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{"adopt", "installed"}, {"install", "missing"}, {"uninstall", "removed"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	if _, err := changes(cfg, State{Scope: "system", Tools: []string{"removed"}}, nil); err == nil {
		t.Fatal("scope change should be rejected while tools remain")
	}
}

func TestCrontabPreservesOtherEntriesAndRemovesManagedBlock(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "uniget")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	m := &Manager{ID: "test"}
	initial := "# unrelated uniget job\n0 1 * * * unrelated\n"
	tools := &config.Tools{Scope: "user", Cron: config.Cron{Enabled: true, Upgrade: "30 0 * * *"}}
	updated, err := m.crontab(initial, tools)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updated, initial) || !strings.Contains(updated, "--user=true upgrade --auto-update") {
		t.Fatalf("unexpected crontab: %s", updated)
	}
	again, err := m.crontab(updated, tools)
	if err != nil || again != updated {
		t.Fatalf("cron should be idempotent: %v\n%s", err, again)
	}
	removed, err := m.crontab(updated, nil)
	if err != nil || removed != initial {
		t.Fatalf("cron removal lost unrelated entries: %v\n%q", err, removed)
	}
	if _, err := m.crontab("# system-setup test begin\n", nil); err == nil {
		t.Fatal("expected malformed block to fail")
	}
}

func TestApplyReconcilesAndRepairsDrift(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{
		"uniget": `#!/bin/sh
	system=false
	while [ "${1#--}" != "$1" ]; do
	  if [ "$1" = "--user=false" ]; then system=true; fi
	  shift
	done
	if [ "$system" = true ]; then printf '[]'; exit 0; fi
	case "$1" in
	  list) awk 'BEGIN {printf "["} {if (NR>1) printf ","; printf "{\"name\":\"%s\"}", $0} END {print "]"}' "$TEST_WORK/installed" ;;
	  install) echo "$2" >> "$TEST_WORK/installed" ;;
	  uninstall) awk -v name="$2" '$0 != name' "$TEST_WORK/installed" > "$TEST_WORK/next" && mv "$TEST_WORK/next" "$TEST_WORK/installed" ;;
	  *) exit 2 ;;
	esac
	`,
		"crontab": `#!/bin/sh
	case "$1" in
	  -l) if [ -f "$TEST_WORK/crontab" ]; then cat "$TEST_WORK/crontab"; else echo "no crontab for test" >&2; exit 1; fi ;;
	  -) cat > "$TEST_WORK/crontab" ;;
	  *) exit 2 ;;
	esac
	`,
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TEST_WORK", dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	if err := os.WriteFile(filepath.Join(dir, "installed"), []byte("preinstalled\nunmanaged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "crontab"), []byte("# unrelated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Tools: &config.Tools{
		Scope: "user", Items: []config.Tool{{Name: "alpha"}, {Name: "preinstalled"}},
		Cron: config.Cron{Enabled: true, Upgrade: "30 0 * * *"},
	}}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	plan, err := manager.Plan(cfg)
	if err != nil || len(plan) != 0 {
		t.Fatalf("second apply should be a no-op: %#v, %v", plan, err)
	}
	cfg.Tools.Items = []config.Tool{{Name: "beta"}}
	cfg.Tools.Cron.Enabled = false
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(filepath.Join(dir, "installed"))
	if err != nil || string(installed) != "unmanaged\nbeta\n" {
		t.Fatalf("unexpected installed tools: %q, %v", installed, err)
	}
	cron, err := os.ReadFile(filepath.Join(dir, "crontab"))
	if err != nil || string(cron) != "# unrelated\n" {
		t.Fatalf("unexpected crontab: %q, %v", cron, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "installed"), []byte("unmanaged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := manager.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	state, err := manager.readState()
	if err != nil || !reflect.DeepEqual(state.Tools, []string{"beta"}) {
		t.Fatalf("unexpected state after drift repair: %#v, %v", state, err)
	}
}
