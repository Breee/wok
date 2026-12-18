package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Breee/system-setup/internal/config"
	"github.com/Breee/system-setup/internal/reconcile"
	"github.com/Breee/system-setup/internal/ui"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func New() *cobra.Command {
	settings := viper.New()
	settings.SetEnvPrefix("WOK")
	_ = settings.BindEnv("config", "WOK_CONFIG", "SETUP_CONFIG")
	settings.AutomaticEnv()
	root := &cobra.Command{
		Use:           "wok",
		Short:         "WOK: Workstation Orchestration Kit",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().String("config", "config", "directory containing YAML resources")
	_ = settings.BindPFlag("config", root.PersistentFlags().Lookup("config"))
	load := func() (*config.Config, error) {
		return config.Load(settings.GetString("config"))
	}
	root.RunE = func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	}
	root.Args = cobra.NoArgs
	root.AddCommand(&cobra.Command{
		Use: "tui", Short: "Open the workstation resource TUI", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI(cmd, settings.GetString("config"), "overview", load)
		},
	})
	root.AddCommand(editCommand(func() string { return settings.GetString("config") }))
	root.AddCommand(&cobra.Command{
		Use: "status", Short: "Show workstation configuration and vault status", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := load()
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Configuration:", settings.GetString("config"))
			if cfg.Tools != nil {
				fmt.Fprintln(cmd.OutOrStdout(), "Tools:", cfg.Tools.Scope)
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Tools: not configured")
			}
			if cfg.Shell != nil {
				fmt.Fprintln(cmd.OutOrStdout(), "Shell: configured")
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Shell: not configured")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Aliases: %d\n", len(cfg.Aliases))
			if cfg.APTPackages != nil {
				fmt.Fprintln(cmd.OutOrStdout(), "APT packages: declared")
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "APT packages: not configured")
			}
			if cfg.Vault == nil {
				fmt.Fprintln(cmd.OutOrStdout(), "Vault: not configured")
				return nil
			}
			if _, err := unlockedVault(cfg); err != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "Vault: %v\n", err)
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Vault: unlocked")
			}
			return nil
		},
	})
	root.AddCommand(&cobra.Command{
		Use: "validate", Short: "Validate configuration", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := load(); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Configuration is valid")
			return nil
		},
	})
	for _, action := range []string{"plan", "apply"} {
		action := action
		command := &cobra.Command{
			Use: action, Short: action + " declared tools, APT packages, and cron", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				cfg, err := load()
				if err != nil {
					return err
				}
				manager, err := reconcile.New(settings.GetString("config"))
				if err != nil {
					return err
				}
				if action == "apply" {
					return manager.ApplyContext(cmd.Context(), cfg)
				}
				changes, err := manager.PlanContext(cmd.Context(), cfg)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Configuration: %s\n", settings.GetString("config"))
				if cfg.Tools != nil {
					fmt.Fprintf(cmd.OutOrStdout(), "Tools and crontab scope: %s\n", cfg.Tools.Scope)
				}
				if len(changes) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "No tool, APT package, or cron changes")
				}
				for _, change := range changes {
					ui.Action(cmd.OutOrStdout(), change.Action, change.Name)
				}
				fmt.Fprintln(cmd.OutOrStdout(), "Shell resources take effect when shell integration is reloaded.")
				return nil
			},
		}
		root.AddCommand(command)
	}
	shell := &cobra.Command{Use: "shell", Short: "Shell integration"}
	shell.AddCommand(&cobra.Command{
		Use: "init bash", Short: "Print Bash initialization", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] != "bash" {
				return fmt.Errorf("unsupported shell %q", args[0])
			}
			cfg, err := load()
			if err != nil {
				return err
			}
			script := ShellInit(cfg)
			if cfg.Vault != nil && (cfg.Vault.UnlockOnShellInit || (cfg.Vault.Passage != nil && cfg.Vault.Passage.ShellIntegration)) {
				binary, err := os.Executable()
				if err != nil {
					return err
				}
				dir, err := filepath.Abs(settings.GetString("config"))
				if err != nil {
					return err
				}
				if cfg.Vault.Passage != nil && cfg.Vault.Passage.ShellIntegration {
					script += passageShellInit(binary, dir)
				}
				if cfg.Vault.UnlockOnShellInit {
					script += vaultShellInit(binary, dir)
				}
			}
			fmt.Fprint(cmd.OutOrStdout(), script)
			return nil
		},
	})
	vault := vaultCommand(load, func() string { return settings.GetString("config") })
	root.AddCommand(shell, vault)
	return root
}

func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func vaultShellInit(binary, dir string) string {
	return fmt.Sprintf("if [[ $- == *i* && -t 0 && -t 1 ]]; then\n  if ! %s --config %s vault ensure; then\n    printf 'wok: vault unlock failed; secrets remain unavailable\\n' >&2\n  fi\nfi\n", quote(binary), quote(dir))
}

func passageShellInit(binary, dir string) string {
	return fmt.Sprintf("__system_setup_passage() { command %s --config %s vault passage \"$@\"; }\nalias pass=__system_setup_passage\nalias passage=__system_setup_passage\n__system_setup_aliases+=(pass passage)\n__system_setup_passage_managed=1\n", quote(binary), quote(dir))
}

func shellPath(path string) string {
	if path == "~" {
		return `"$HOME"`
	}
	if strings.HasPrefix(path, "~/") {
		return `"$HOME"/` + quote(path[2:])
	}
	return quote(path)
}

func kubernetesShellInit(cfg *config.Config, kube *config.KubernetesShell) string {
	var out strings.Builder
	if kube.KubeconfigDirectory != "" {
		fmt.Fprintf(&out, `__wok_kube_dir=%s
if [[ -d "$__wok_kube_dir" ]]; then
  __wok_kube_paths=()
  for __wok_kube_file in "$__wok_kube_dir"/*; do
    [[ -f "$__wok_kube_file" && "$__wok_kube_file" != *.aes ]] || continue
    if [[ "$__wok_kube_file" == *:* ]]; then
      printf 'wok: skipping kubeconfig path containing a colon: %%s\n' "$__wok_kube_file" >&2
      continue
    fi
    __wok_kube_paths+=("$__wok_kube_file")
  done
  if (( ${#__wok_kube_paths[@]} )); then
    KUBECONFIG=$(IFS=:; printf '%%s' "${__wok_kube_paths[*]}")
    export KUBECONFIG
  else
    printf 'wok: no kubeconfig files found; leaving KUBECONFIG unchanged\n' >&2
  fi
else
  printf 'wok: kubeconfig directory not found: %%s\n' "$__wok_kube_dir" >&2
fi
unset __wok_kube_dir __wok_kube_file __wok_kube_paths
`, shellPath(kube.KubeconfigDirectory))
	}
	if kube.Kuberc != "" {
		path := kube.Kuberc
		if !filepath.IsAbs(path) && path != "~" && !strings.HasPrefix(path, "~/") {
			absolute, err := filepath.Abs(filepath.Join(filepath.Dir(cfg.Sources["Shell"]), path))
			if err != nil {
				out.WriteString("printf 'wok: cannot resolve kuberc path\\n' >&2\n")
				path = ""
			} else {
				path = absolute
			}
		}
		if path != "" {
			fmt.Fprintf(&out, `__wok_kuberc=%s
if [[ -f "$__wok_kuberc" ]]; then
  export KUBERC="$__wok_kuberc" KUBECTL_KUBERC=true
else
  printf 'wok: kuberc file not found: %%s\n' "$__wok_kuberc" >&2
fi
unset __wok_kuberc
`, shellPath(path))
		}
	}
	if kube.Editor != "" {
		fmt.Fprintf(&out, "export KUBE_EDITOR=%s\n", quote(kube.Editor))
	}
	if kube.Completion {
		out.WriteString(`if [[ $- == *i* ]]; then
  if command -v kubectl >/dev/null 2>&1; then
    if __wok_kubectl_completion=$(kubectl completion bash); then
      eval "$__wok_kubectl_completion"
      if declare -F __start_kubectl >/dev/null; then complete -F __start_kubectl k; fi
    else
      printf 'wok: kubectl completion initialization failed\n' >&2
    fi
    unset __wok_kubectl_completion
  else
    printf 'wok: kubectl completion is configured but kubectl is not installed\n' >&2
  fi
fi
`)
		if cfg.Aliases["ks"] == "kubeswitch" {
			out.WriteString(`if [[ $- == *i* ]]; then
  if command -v kubeswitch >/dev/null 2>&1; then
    if __wok_kubeswitch_completion=$(kubeswitch completion bash); then
      eval "$__wok_kubeswitch_completion"
    else
      printf 'wok: kubeswitch completion initialization failed\n' >&2
    fi
    unset __wok_kubeswitch_completion
  else
    printf 'wok: ks is configured but kubeswitch is not installed\n' >&2
  fi
fi
`)
		}
	}
	return out.String()
}

func ShellInit(cfg *config.Config) string {
	var out strings.Builder
	out.WriteString("if declare -p __system_setup_aliases >/dev/null 2>&1; then\n")
	out.WriteString("  for __system_setup_alias in \"${__system_setup_aliases[@]}\"; do unalias \"$__system_setup_alias\" 2>/dev/null || :; done\nfi\n")
	out.WriteString("__system_setup_aliases=()\n")
	out.WriteString("if [[ ${__system_setup_passage_managed:-} == 1 ]]; then unset -f __system_setup_passage; unset __system_setup_passage_managed; fi\n")
	out.WriteString("if [[ ${__system_setup_try:-} == 1 ]]; then unset -f try; unset __system_setup_try; fi\n")
	out.WriteString("if [[ ${__system_setup_cdr:-} == 1 ]]; then unset -f cdr; unset __system_setup_cdr; fi\n")
	var names []string
	for name := range cfg.Aliases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&out, "alias %s=%s\n", name, quote(cfg.Aliases[name]))
		fmt.Fprintf(&out, "__system_setup_aliases+=(%s)\n", quote(name))
	}
	if cfg.Shell != nil {
		if cfg.Shell.StarshipConfig != "" {
			path := cfg.Shell.StarshipConfig
			if !filepath.IsAbs(path) {
				absolute, err := filepath.Abs(filepath.Join(filepath.Dir(cfg.Sources["Shell"]), path))
				if err != nil {
					out.WriteString("printf 'wok: cannot resolve Starship config path\\n' >&2\n")
				} else {
					path = absolute
				}
			}
			fmt.Fprintf(&out, "if [[ ! -f %s ]]; then printf 'wok: Starship config not found: %%s\\n' %s >&2; else export STARSHIP_CONFIG=%s; fi\n", quote(path), quote(path), quote(path))
		}
		if cfg.Shell.SofkaConfig != "" {
			path := cfg.Shell.SofkaConfig
			if !filepath.IsAbs(path) {
				absolute, err := filepath.Abs(filepath.Join(filepath.Dir(cfg.Sources["Shell"]), path))
				if err != nil {
					out.WriteString("printf 'wok: cannot resolve Sofka config path\\n' >&2\n")
					path = ""
				} else {
					path = absolute
				}
			}
			if path != "" {
				dir := filepath.Dir(path)
				fmt.Fprintf(&out, "if [[ ! -f %s ]]; then printf 'wok: Sofka config not found: %%s\\n' %s >&2; else export SOFKA_CONFIG_DIR=%s; fi\n", quote(path), quote(path), quote(dir))
			}
		}
		if cfg.Shell.Prompt == "starship" {
			out.WriteString(`if command -v starship >/dev/null 2>&1; then
  if __wok_starship_init=$(starship init bash); then
    eval "$__wok_starship_init"
  else
    printf 'wok: starship initialization failed\n' >&2
  fi
  unset __wok_starship_init
else
  printf 'wok: starship is configured but not installed\n' >&2
fi
`)
		}
		if cfg.Shell.Fzf {
			out.WriteString("if command -v fzf >/dev/null 2>&1; then eval \"$(fzf --bash)\"; fi\n")
		}
		if cfg.Shell.Zoxide {
			out.WriteString("if command -v zoxide >/dev/null 2>&1; then eval \"$(zoxide init bash)\"; fi\n")
		}
		if cfg.Shell.TryDirectory != "" {
			fmt.Fprintf(&out, `if __system_setup_try_binary=$(type -P try); then
  :
elif [[ -x "$HOME/.local/bin/try" ]]; then
  __system_setup_try_binary="$HOME/.local/bin/try"
else
  __system_setup_try_binary=
  printf 'wok: try is configured but not installed; install jtnovellis/try yourself\n' >&2
fi
if [[ -n "$__system_setup_try_binary" ]]; then
  if __system_setup_try_init=$("$__system_setup_try_binary" init %s); then
    eval "$__system_setup_try_init"
    __system_setup_try=1
  else
    printf 'wok: try initialization failed\n' >&2
  fi
fi
unset __system_setup_try_init __system_setup_try_binary
`, quote(cfg.Shell.TryDirectory))
		}
		if cfg.Shell.ReposDirectory != "" {
			out.WriteString(strings.ReplaceAll(`cdr() {
  local __cdr_url=${1-} __cdr_repo __cdr_path
  if [[ $# -ne 1 ]]; then
    printf 'usage: cdr GIT_URL\n' >&2
    return 2
  fi
  case "$__cdr_url" in
    https://*) __cdr_repo=${__cdr_url#https://} ;;
    ssh://git@*/*) __cdr_repo=${__cdr_url#ssh://git@} ;;
    git@*:*/*) __cdr_repo=${__cdr_url#git@}; __cdr_repo=${__cdr_repo/:/\/} ;;
    *)
      printf 'cdr: URL must start with https:// or git@HOST:\n' >&2
      return 2
      ;;
  esac
  __cdr_repo=${__cdr_repo%%\?*}
  __cdr_repo=${__cdr_repo%%\#*}
  __cdr_repo=${__cdr_repo%.git}
  if [[ "${__cdr_repo%%/*}" == *:* ]]; then
    __cdr_repo=${__cdr_repo%%:*}/${__cdr_repo#*/}
  fi
  if [[ -z "$__cdr_repo" || "$__cdr_repo" == /* || "$__cdr_repo" == -* || "$__cdr_repo" == *\\* || "$__cdr_repo" == *[[:cntrl:]]* ]]; then
    printf 'cdr: invalid repository URL\n' >&2
    return 2
  fi
  local __cdr_part
  IFS=/ read -r -a __cdr_parts <<< "$__cdr_repo"
  for __cdr_part in "${__cdr_parts[@]}"; do
    if [[ -z "$__cdr_part" || "$__cdr_part" == .* || "$__cdr_part" == *' '* ]]; then
      printf 'cdr: invalid repository path\n' >&2
      return 2
    fi
  done
  __cdr_path=__WOK_REPOS_DIRECTORY__/"$__cdr_repo"
  if [[ -e "$__cdr_path" && ! -d "$__cdr_path" ]]; then
    printf 'cdr: destination exists and is not a directory: %%s\n' "$__cdr_path" >&2
    return 1
  fi
  if [[ ! -d "$__cdr_path" ]]; then
    if ! command git clone "$__cdr_url" "$__cdr_path"; then
      return 1
    fi
  fi
  builtin cd -- "$__cdr_path"
}
__system_setup_cdr=1
`, "__WOK_REPOS_DIRECTORY__", quote(cfg.Shell.ReposDirectory)))
		}
		if cfg.Shell.Kubernetes != nil {
			out.WriteString(kubernetesShellInit(cfg, cfg.Shell.Kubernetes))
		}
	}
	return out.String()
}

func runInteractive(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
