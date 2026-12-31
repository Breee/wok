package config

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/robfig/cron/v3"
	"go.yaml.in/yaml/v3"
)

const Version = "config.wachter.sh/v1alpha1"

type Metadata struct {
	Name string `yaml:"name"`
}

type Tools struct {
	Scope string                  `yaml:"scope"`
	Items []Tool                  `yaml:"items"`
	Hooks map[string]InstallHooks `yaml:"hooks,omitempty"`
	Cron  Cron                    `yaml:"cron"`
}

type Tool struct {
	Name  string       `yaml:"name"`
	Hooks InstallHooks `yaml:"hooks,omitempty"`
}

func (t *Tool) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		return node.Decode(&t.Name)
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("tool must be a name or name/hooks mapping")
	}
	for i := 0; i < len(node.Content); i += 2 {
		if key := node.Content[i].Value; key != "name" && key != "hooks" {
			return fmt.Errorf("field %s not found in tool", key)
		}
	}
	type plain Tool
	return node.Decode((*plain)(t))
}

type plainTool Tool

func (t Tools) HooksFor(name string) InstallHooks {
	hooks := t.Hooks[name]
	for _, item := range t.Items {
		if item.Name != name {
			continue
		}
		if len(item.Hooks.BeforeInstall) > 0 {
			hooks.BeforeInstall = item.Hooks.BeforeInstall
		}
		if len(item.Hooks.AfterInstall) > 0 {
			hooks.AfterInstall = item.Hooks.AfterInstall
		}
	}
	return hooks
}

type InstallHooks struct {
	BeforeInstall []string `yaml:"beforeInstall,omitempty"`
	AfterInstall  []string `yaml:"afterInstall,omitempty"`
}

type Cron struct {
	Enabled     bool   `yaml:"enabled"`
	Upgrade     string `yaml:"upgrade"`
	SelfUpgrade string `yaml:"selfUpgrade"`
}

type APTPackages struct {
	Packages []Tool                  `yaml:"packages"`
	Hooks    map[string]InstallHooks `yaml:"hooks,omitempty"`
}

func (p APTPackages) HooksFor(name string) InstallHooks {
	return Tools{Items: p.Packages, Hooks: p.Hooks}.HooksFor(name)
}

func validateInstallHooks(kind string, declared map[string]bool, hooks map[string]InstallHooks) error {
	for name, hook := range hooks {
		if !declared[name] {
			return fmt.Errorf("undeclared %s hook name %q", kind, name)
		}
		for phase, commands := range map[string][]string{"beforeInstall": hook.BeforeInstall, "afterInstall": hook.AfterInstall} {
			for _, command := range commands {
				if strings.TrimSpace(command) == "" || strings.ContainsRune(command, '\x00') {
					return fmt.Errorf("invalid %s command for %s %q", phase, kind, name)
				}
			}
		}
	}
	return nil
}

type Shell struct {
	Fzf            bool   `yaml:"fzf"`
	Zoxide         bool   `yaml:"zoxide"`
	TryDirectory   string `yaml:"tryDirectory"`
	ReposDirectory string `yaml:"reposDirectory"`
}

// Swap declares whether the listed swap files are active. Enabled is a
// pointer so that omitting it is an error rather than an implicit false.
type Swap struct {
	Enabled   *bool    `yaml:"enabled"`
	Fstab     *bool    `yaml:"fstab"`
	SwapFiles []string `yaml:"swapFiles"`
}

// ManageFstab reports whether /etc/fstab entries are managed (default true).
func (s Swap) ManageFstab() bool { return s.Fstab == nil || *s.Fstab }

type Prompt struct {
	Type   string `yaml:"type"`
	Config string `yaml:"config"`
}

type Kubernetes struct {
	KubeconfigDirectory string `yaml:"kubeconfigDirectory"`
	Kuberc              string `yaml:"kuberc"`
	Editor              string `yaml:"editor"`
	Completion          bool   `yaml:"completion"`
	SofkaConfig         string `yaml:"sofkaConfig"`
}

type Vault struct {
	EncryptedDir      string   `yaml:"encryptedDir"`
	MountDir          string   `yaml:"mountDir"`
	UnlockOnShellInit bool     `yaml:"unlockOnShellInit"`
	Passage           *Passage `yaml:"passage"`
}

type Passage struct {
	ShellIntegration  bool                `yaml:"shellIntegration"`
	Recipients        map[string][]string `yaml:"recipients"`
	YubiKeyRecipients []string            `yaml:"yubikeyRecipients,omitempty"`
}

type resource[T any] struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Metadata   Metadata `yaml:"metadata"`
	Spec       T        `yaml:"spec"`
}

type Config struct {
	Tools        *Tools
	APTPackages  *APTPackages
	Shell        *Shell
	Prompt       *Prompt
	Kubernetes   *Kubernetes
	Vault        *Vault
	Swap         *Swap
	Aliases      map[string]string
	Sources      map[string]string
	AliasSources map[string]string
}

var (
	namePattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]*$`)
	aliasPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]*$`)
	cronField    = regexp.MustCompile(`^[0-9*/,-]+$`)
)

func Load(dir string) (*Config, error) {
	cfg := &Config{
		Aliases:      make(map[string]string),
		Sources:      make(map[string]string),
		AliasSources: make(map[string]string),
	}
	var paths []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && (strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml")) {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, fmt.Errorf("no YAML resources found in %s", dir)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		if err := loadFile(cfg, path, seen); err != nil {
			return nil, err
		}
	}
	if cfg.Tools != nil {
		if cfg.Tools.Scope != "user" && cfg.Tools.Scope != "system" {
			return nil, fmt.Errorf("Tools scope must be user or system")
		}
		names := map[string]bool{}
		for _, item := range cfg.Tools.Items {
			name := item.Name
			if !namePattern.MatchString(name) || names[name] {
				return nil, fmt.Errorf("invalid or duplicate tool name %q", name)
			}
			names[name] = true
		}
		if err := validateInstallHooks("tool", names, cfg.Tools.Hooks); err != nil {
			return nil, err
		}
		if cfg.Tools.Cron.Enabled {
			for i, schedule := range []string{cfg.Tools.Cron.Upgrade, cfg.Tools.Cron.SelfUpgrade} {
				if i == 1 && schedule == "" {
					continue
				}
				fields := strings.Fields(schedule)
				if len(fields) != 5 {
					return nil, fmt.Errorf("cron schedule must contain five fields: %q", schedule)
				}
				for _, field := range fields {
					if !cronField.MatchString(field) {
						return nil, fmt.Errorf("invalid cron field %q", field)
					}
				}
				parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
				if _, err := parser.Parse(schedule); err != nil {
					return nil, fmt.Errorf("invalid cron schedule %q: %w", schedule, err)
				}
			}
		}
	}
	if cfg.APTPackages != nil {
		names := map[string]bool{}
		for _, item := range cfg.APTPackages.Packages {
			name := item.Name
			if !namePattern.MatchString(name) || names[name] {
				return nil, fmt.Errorf("invalid or duplicate APT package name %q", name)
			}
			names[name] = true
		}
		if err := validateInstallHooks("APT package", names, cfg.APTPackages.Hooks); err != nil {
			return nil, err
		}
	}
	if cfg.Prompt != nil && cfg.Prompt.Type != "" && cfg.Prompt.Type != "starship" {
		return nil, fmt.Errorf("unsupported prompt type %q", cfg.Prompt.Type)
	}
	configPaths := map[string]string{}
	if cfg.Prompt != nil {
		configPaths["Prompt"] = cfg.Prompt.Config
	}
	if cfg.Kubernetes != nil {
		configPaths["Kubernetes"] = cfg.Kubernetes.SofkaConfig
	}
	for kind, path := range configPaths {
		if strings.ContainsRune(path, '\x00') {
			return nil, fmt.Errorf("%s config path contains a NUL byte", kind)
		}
		if strings.HasPrefix(path, "~") {
			expanded, err := ExpandHome(path)
			if err != nil {
				return nil, fmt.Errorf("%s config path: %w", kind, err)
			}
			if kind == "Prompt" {
				cfg.Prompt.Config = expanded
			} else {
				cfg.Kubernetes.SofkaConfig = expanded
			}
		}
	}
	if cfg.Kubernetes != nil && cfg.Kubernetes.KubeconfigDirectory != "" {
		if _, err := ExpandHome(cfg.Kubernetes.KubeconfigDirectory); err != nil {
			return nil, fmt.Errorf("kubeconfigDirectory: %w", err)
		}
	}
	if cfg.Shell != nil && cfg.Shell.TryDirectory != "" {
		path, err := ExpandHome(cfg.Shell.TryDirectory)
		if err != nil {
			return nil, fmt.Errorf("shell tryDirectory: %w", err)
		}
		cfg.Shell.TryDirectory = path
	}
	if cfg.Shell != nil && cfg.Shell.ReposDirectory != "" {
		path, err := ExpandHome(cfg.Shell.ReposDirectory)
		if err != nil {
			return nil, fmt.Errorf("shell reposDirectory: %w", err)
		}
		cfg.Shell.ReposDirectory = path
	}
	if cfg.Swap != nil {
		if cfg.Swap.Enabled == nil {
			return nil, fmt.Errorf("Swap enabled must be set explicitly to true or false")
		}
		if !*cfg.Swap.Enabled && len(cfg.Swap.SwapFiles) == 0 {
			return nil, fmt.Errorf("Swap swapFiles must list at least one absolute path when enabled is false")
		}
		seenSwap := map[string]bool{}
		for _, path := range cfg.Swap.SwapFiles {
			if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path, " \t\r\n\x00#") || seenSwap[path] {
				return nil, fmt.Errorf("invalid or duplicate Swap swapFiles path %q (must be clean, absolute, without whitespace)", path)
			}
			seenSwap[path] = true
		}
	}
	if cfg.Vault != nil && (cfg.Vault.EncryptedDir == "" || cfg.Vault.MountDir == "") {
		return nil, fmt.Errorf("vault encryptedDir and mountDir are required")
	}
	if cfg.Vault != nil {
		if cfg.Vault.Passage != nil {
			for _, recipient := range cfg.Vault.Passage.YubiKeyRecipients {
				if strings.TrimSpace(recipient) != recipient || !strings.HasPrefix(recipient, "age1tagpq1") || strings.ContainsAny(recipient, " \t\r\n\x00") {
					return nil, fmt.Errorf("invalid hybrid PQ YubiKey recipient")
				}
			}
			for collection, recipients := range cfg.Vault.Passage.Recipients {
				if collection != "." && (collection == "" || filepath.IsAbs(collection) || filepath.Clean(collection) != collection || collection == ".." || strings.HasPrefix(collection, "../") || strings.ContainsAny(collection, "\\\x00\r\n")) {
					return nil, fmt.Errorf("invalid Passage collection %q", collection)
				}
				if len(recipients) == 0 {
					return nil, fmt.Errorf("Passage collection %q requires recipients", collection)
				}
				for _, recipient := range recipients {
					if strings.TrimSpace(recipient) != recipient || recipient == "" || strings.HasPrefix(recipient, "#") || strings.ContainsAny(recipient, " \t\r\n\x00") {
						return nil, fmt.Errorf("invalid Passage recipient in %q", collection)
					}
				}
			}
		}
		encrypted, err := ExpandHome(cfg.Vault.EncryptedDir)
		if err != nil {
			return nil, err
		}
		mount, err := ExpandHome(cfg.Vault.MountDir)
		if err != nil {
			return nil, err
		}
		if containsPath(encrypted, mount) || containsPath(mount, encrypted) {
			return nil, fmt.Errorf("vault directories must be distinct and non-overlapping")
		}
	}
	return cfg, nil
}

func containsPath(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func loadFile(cfg *Config, path string, seen map[string]bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var node yaml.Node
		if err := dec.Decode(&node); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if len(node.Content) == 0 {
			continue
		}
		var header struct {
			APIVersion string   `yaml:"apiVersion"`
			Kind       string   `yaml:"kind"`
			Metadata   Metadata `yaml:"metadata"`
		}
		if err := node.Decode(&header); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if header.APIVersion != Version || !namePattern.MatchString(header.Metadata.Name) {
			return fmt.Errorf("%s: invalid apiVersion or metadata.name", path)
		}
		key := header.Kind + "/" + header.Metadata.Name
		if seen[key] {
			return fmt.Errorf("%s: duplicate resource %s", path, key)
		}
		seen[key] = true
		raw, err := yaml.Marshal(&node)
		if err != nil {
			return err
		}
		strict := yaml.NewDecoder(bytes.NewReader(raw))
		strict.KnownFields(true)
		switch header.Kind {
		case "Tools":
			var r resource[Tools]
			err = strict.Decode(&r)
			if cfg.Tools != nil {
				return fmt.Errorf("%s: only one Tools resource is supported", path)
			}
			cfg.Tools = &r.Spec
		case "APTPackages":
			var r resource[APTPackages]
			err = strict.Decode(&r)
			if cfg.APTPackages != nil {
				return fmt.Errorf("%s: only one APTPackages resource is supported", path)
			}
			cfg.APTPackages = &r.Spec
		case "Shell":
			var r resource[Shell]
			err = strict.Decode(&r)
			if cfg.Shell != nil {
				return fmt.Errorf("%s: only one Shell resource is supported", path)
			}
			cfg.Shell = &r.Spec
		case "Prompt":
			var r resource[Prompt]
			err = strict.Decode(&r)
			if cfg.Prompt != nil {
				return fmt.Errorf("%s: only one Prompt resource is supported", path)
			}
			cfg.Prompt = &r.Spec
		case "Kubernetes":
			var r resource[Kubernetes]
			err = strict.Decode(&r)
			if cfg.Kubernetes != nil {
				return fmt.Errorf("%s: only one Kubernetes resource is supported", path)
			}
			cfg.Kubernetes = &r.Spec
		case "Vault":
			var r resource[Vault]
			err = strict.Decode(&r)
			if cfg.Vault != nil {
				return fmt.Errorf("%s: only one Vault resource is supported", path)
			}
			cfg.Vault = &r.Spec
		case "Swap":
			var r resource[Swap]
			err = strict.Decode(&r)
			if cfg.Swap != nil {
				return fmt.Errorf("%s: only one Swap resource is supported", path)
			}
			cfg.Swap = &r.Spec
		case "Aliases":
			var r resource[map[string]string]
			err = strict.Decode(&r)
			for name, command := range r.Spec {
				if !aliasPattern.MatchString(name) || strings.TrimSpace(command) == "" || strings.ContainsAny(command, "\x00\r\n") {
					return fmt.Errorf("%s: invalid alias %q", path, name)
				}
				if _, exists := cfg.Aliases[name]; exists {
					return fmt.Errorf("%s: duplicate alias %q", path, name)
				}
				cfg.Aliases[name] = command
				cfg.AliasSources[name] = path
			}
		default:
			return fmt.Errorf("%s: unsupported kind %q", path, header.Kind)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		cfg.Sources[header.Kind] = path
	}
}

func ExpandHome(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			path = home
		} else {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("path must be absolute or start with ~/: %q", path)
	}
	return filepath.Clean(path), nil
}
