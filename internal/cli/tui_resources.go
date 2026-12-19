package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Breee/wok/internal/config"
	"github.com/Breee/wok/internal/reconcile"
)

func resourceHeaders(view string) []string {
	switch view {
	case "overview":
		return []string{"AREA", "READINESS", "NEXT ACTION"}
	case "tools":
		return []string{"NAME", "DESIRED", "INSTALLED VERSION", "ACTION"}
	case "shell":
		return []string{"SETTING", "DECLARED", "AVAILABLE", "ACTIVATION"}
	case "aliases":
		return []string{"NAME", "COMMAND", "SOURCE"}
	case "vault":
		return []string{"COLLECTION", "PROTECTION", "READINESS", "ENTRIES"}
	case "secrets":
		return []string{"NAME", "COLLECTION", "DECLARED ACCESS"}
	case "changes":
		return []string{"OPERATION", "TARGET", "IMPACT"}
	case "activity":
		return []string{"TIME", "ACTION", "RESULT"}
	}
	return nil
}

func inspectResources(ctx context.Context, dir, view string, cfg *config.Config) ([]resourceRow, error) {
	var rows []resourceRow
	switch view {
	case "overview":
		areas := []struct{ name, source, next string }{
			{"Tools", "Tools", "Inspect installed state / preview changes"},
			{"APT packages", "APTPackages", "Preview installed/missing packages"},
			{"Shell", "Shell", "Inspect integrations / initialization line"},
			{"Aliases", "Aliases", "Filter aliases / edit owning file"},
			{"Vault", "Vault", "Initialize / unlock / edit Access"},
		}
		for _, area := range areas {
			state := "not declared"
			if cfg.Sources[area.source] != "" {
				state = "declared"
			}
			if area.name == "Tools" {
				if _, err := exec.LookPath("uniget"); err != nil {
					state = "uniget missing; tool inspection blocked"
				}
			}
			if area.name == "APT packages" && cfg.APTPackages != nil {
				if _, err := exec.LookPath("dpkg-query"); err != nil {
					state = "dpkg-query missing; package inspection blocked"
				}
			}
			if area.name == "Vault" && cfg.Vault != nil {
				_, err := unlockedVault(cfg)
				state = "unlocked"
				if err != nil {
					state = err.Error()
				}
			}
			rows = append(rows, resourceRow{cells: []string{area.name, state, area.next}, source: cfg.Sources[area.source]})
		}
		for _, name := range []string{"Secrets", "Changes", "Activity"} {
			rows = append(rows, resourceRow{cells: []string{name, "Enter to inspect", ""}})
		}
	case "tools":
		if cfg.Tools == nil {
			return nil, nil
		}
		inventory, err := reconcile.Inventory(ctx, cfg.Tools.Scope)
		if err != nil {
			return nil, err
		}
		manager, err := reconcile.New(dir)
		if err != nil {
			return nil, err
		}
		changes, planErr := manager.PlanContext(ctx, cfg)
		actions := map[string]string{}
		for _, change := range changes {
			actions[change.Name] = change.Action
		}
		desired := map[string]bool{}
		for _, name := range cfg.Tools.Items {
			desired[name] = true
		}
		names := map[string]bool{}
		for name := range desired {
			names[name] = true
		}
		for name := range inventory {
			names[name] = true
		}
		for _, change := range changes {
			if change.Action != "update" {
				names[change.Name] = true
			}
		}
		for name := range names {
			want, action, version := "unmanaged", "preserve", "not installed"
			if desired[name] {
				want, action = "present", "no change"
			}
			if value, ok := inventory[name]; ok {
				version = value + " (" + cfg.Tools.Scope + ")"
			}
			if value := actions[name]; value != "" {
				action = value
			}
			if planErr != nil {
				action = "plan unavailable"
			}
			rows = append(rows, resourceRow{cells: []string{name, want, version, action},
				source: cfg.Sources["Tools"], detail: "Scope: " + cfg.Tools.Scope + "\nOnly previously owned tools may be removed.\nInstalled version is not a latest-version check."})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].cells[0] < rows[j].cells[0] })
		return rows, planErr
	case "shell":
		settings := []struct{ name, value, binary, source string }{}
		if cfg.Prompt != nil {
			settings = append(settings, struct{ name, value, binary, source string }{"prompt", cfg.Prompt.Type, cfg.Prompt.Type, "Prompt"})
		}
		if cfg.Shell != nil {
			settings = append(settings,
				struct{ name, value, binary, source string }{"fzf", fmt.Sprint(cfg.Shell.Fzf), "fzf", "Shell"},
				struct{ name, value, binary, source string }{"zoxide", fmt.Sprint(cfg.Shell.Zoxide), "zoxide", "Shell"},
				struct{ name, value, binary, source string }{"tryDirectory", cfg.Shell.TryDirectory, "try", "Shell"})
		}
		for _, setting := range settings {
			available := "disabled"
			if setting.value != "" && setting.value != "false" {
				available = "available"
				_, err := exec.LookPath(setting.binary)
				if setting.binary == "try" && err != nil {
					home, homeErr := os.UserHomeDir()
					if homeErr == nil {
						info, statErr := os.Stat(filepath.Join(home, ".local/bin/try"))
						if statErr == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
							err = nil
						}
					}
				}
				if err != nil {
					available = "missing executable"
				}
			}
			rows = append(rows, resourceRow{cells: []string{setting.name, setting.value, available, "parent shell: reload"},
				source: cfg.Sources[setting.source], detail: "WOK cannot inspect or modify its parent shell's active integrations.\nUse s for the exact initialization line. Saving is not applying."})
		}
	case "aliases":
		var names []string
		for name := range cfg.Aliases {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			rows = append(rows, resourceRow{cells: []string{name, cfg.Aliases[name], cfg.AliasSources[name]},
				source: cfg.AliasSources[name], detail: "Declared command: " + cfg.Aliases[name] + "\nSource: " + cfg.AliasSources[name] + "\nReload shell initialization to activate edits."})
		}
	case "vault", "secrets":
		if cfg.Vault == nil {
			return nil, fmt.Errorf("no Vault configured; add a Vault YAML resource")
		}
		mount, err := unlockedVault(cfg)
		if err != nil {
			if view == "secrets" {
				return nil, err
			}
			return []resourceRow{{cells: []string{"Vault", "-", err.Error(), "-"}, source: cfg.Sources["Vault"],
				detail: "I initializes a fresh vault. u unlocks it. Existing data is never replaced."}}, nil
		}
		entries, err := listSecrets(filepath.Join(mount, "store"))
		if err != nil {
			return nil, err
		}
		recipients := map[string][]string{}
		if cfg.Vault.Passage != nil {
			recipients = cfg.Vault.Passage.Recipients
		}
		if view == "secrets" {
			for _, name := range entries {
				collection := secretCollection(name, recipients)
				protection, protectionErr := VerifiedRecipientProtection(recipients[collection], filepath.Join(mount, "identities"))
				if protectionErr != nil || protection == "" {
					protection = "unconfigured / mixed / unverified"
				}
				rows = append(rows, resourceRow{cells: []string{name, collection, protection},
					source: cfg.Sources["Vault"], detail: "Declared Access is not proof of existing ciphertext protection.\nNo secret was decrypted to build this list.\nOnly explicit v reveals or c copies."})
			}
			return rows, nil
		}
		identityErr := regularVaultFile(filepath.Join(mount, "identities"), true)
		if len(recipients) == 0 {
			return []resourceRow{{cells: []string{"Vault", "no Access configured", "unlocked; n/h setup", fmt.Sprint(len(entries))},
				source: cfg.Sources["Vault"], detail: "n creates a software identity. h imports an exported YubiKey identity.\ne edits public recipient collections in Vault YAML; p previews Access; a applies.\nNo device is provisioned or overwritten.\nMount source is not authenticated by filesystem-type detection."}}, nil
		}
		var names []string
		for name := range recipients {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, collection := range names {
			protection, protectionErr := VerifiedRecipientProtection(recipients[collection], filepath.Join(mount, "identities"))
			if protectionErr != nil || protection == "" {
				protection = "mixed / unsupported / unverified"
			}
			readiness := "ready for writes"
			readinessDetail := ""
			if protectionErr != nil {
				readiness = "Access verification required"
				readinessDetail = protectionErr.Error()
			} else if identityErr != nil {
				readiness = "identity setup required"
				readinessDetail = identityErr.Error()
			} else if err := collectionAccessReady(storePath(mount, collection), recipients[collection]); err != nil {
				readiness = "Access not applied / mismatch"
				readinessDetail = err.Error()
			}
			count := 0
			for _, entry := range entries {
				if secretCollection(entry, recipients) == collection {
					count++
				}
			}
			rows = append(rows, resourceRow{cells: []string{collection, protection, readiness, fmt.Sprint(count)},
				source: cfg.Sources["Vault"], detail: readinessDetail + "\nPublic recipients:\n" + strings.Join(recipients[collection], "\n") +
					"\n\nRecipients are alternatives, not multiple required factors.\nExisting ciphertext does not change with YAML.\nUse p to compare applied Access; e edits YAML; a explicitly applies.\nMount detection does not prove encrypted-source identity."})
		}
	case "changes":
		manager, err := reconcile.New(dir)
		if err != nil {
			return nil, err
		}
		changes, err := manager.PlanContext(ctx, cfg)
		if err != nil {
			return nil, err
		}
		for _, change := range changes {
			impact := "managed declaration"
			if change.Action == "uninstall" {
				impact = "REMOVE owned tool"
			}
			if change.Action == "forget apt" {
				impact = "forget ownership; leave package installed"
			}
			if change.Action == "update" {
				impact = "cron upgrades ALL installed tools in scope"
			}
			rows = append(rows, resourceRow{cells: []string{change.Action, change.Name, impact},
				source: cfg.Sources["Tools"], detail: "Only tool/cron changes are applied here.\nShell changes require reload. Access changes are separately previewed/applied in Vault."})
		}
	}
	return rows, nil
}

func storePath(mount, collection string) string {
	return filepath.Join(mount, "store", collection, ".age-recipients")
}

func collectionAccessReady(path string, recipients []string) error {
	if err := regularVaultFile(path, false); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var actual []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			actual = append(actual, line)
		}
	}
	want := append([]string(nil), recipients...)
	sort.Strings(actual)
	sort.Strings(want)
	if strings.Join(actual, "\n") != strings.Join(want, "\n") {
		return fmt.Errorf("applied recipients differ from YAML; preview Access (p); existing entries need migration")
	}
	return nil
}

func secretCollection(name string, recipients map[string][]string) string {
	best := ""
	for collection := range recipients {
		if collection == "." && best == "" {
			best = "."
		}
		if strings.HasPrefix(name, collection+"/") && len(collection) > len(best) {
			best = collection
		}
	}
	return best
}
