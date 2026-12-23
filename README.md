# WOK - Workstation Orchestration Kit

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="img/Neon%20WOK%20Cyberpunk%20CLI%20Logo-1.png">
    <source media="(prefers-color-scheme: light)" srcset="img/Neon%20WOK%20logo%20for%20GitHub%20light%20mode-2.png">
    <img alt="WOK logo" src="img/Neon%20WOK%20Cyberpunk%20CLI%20Logo-1.png">
  </picture>
</p>

A cyberpunk kitchen for declarative workstation setup and selected
hardware-protected secrets.

The Go CLI reads independent YAML resources from `config/`: `Tools`,
`APTPackages`, `Shell`, `Prompt`, `Kubernetes`, `Aliases`, and `Vault`, all at
`config.wachter.sh/v1alpha1`. Application-specific
configuration is not managed yet.

[Documentation](https://breee.github.io/docs/wok/) ·
[Releases](https://github.com/Breee/wok/releases)

## Get started

Requires Linux and, for tool reconciliation, Uniget and `crontab`. The commands
below download the latest release for your architecture, verify its checksum,
and install the binary:

```bash
version=$(curl -fsSL https://api.github.com/repos/Breee/wok/releases/latest | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
arch=amd64  # or arm64
base="https://github.com/Breee/wok/releases/download/${version}"
archive="wok_${version}_linux-${arch}.tar.gz"
curl -fLO "${base}/${archive}"
curl -fLO "${base}/SHA256SUMS"
grep " dist/${archive}$" SHA256SUMS | sed "s| dist/| |" | sha256sum -c -
tar -xzf "${archive}"
sudo install -m 0755 wok /usr/local/bin/wok
```

To pin a specific release, set `version` yourself, for example `version=v0.1.0`.

The archive also contains example configuration under `config/`. Copy it to a
writable directory before customizing it. A Vault resource is optional: copy
`examples/vault.yaml` to `config/vault.yaml`, review its paths, and add
your own recipients. Never commit identities, passwords, or decrypted secrets.

Alternatively, install a stable module version with Go 1.26 or newer:

```bash
go install github.com/Breee/wok@v0.1.0
```

Or build from this checkout:

```bash
make build
./wok --config ./config validate
sudo -v
./wok --config ./config plan
./wok --config ./config vault list
```

The bundled configuration uses **system** scope, matching `sudo uniget list
--installed -o json`. WOK reads `installed_version`, not the available/latest
version. One shared sudo runner handles system inventory, installs/removals,
and root crontab reads/writes. It uses `sudo -n`: authenticate first with
`sudo -v`. Failed authentication is an error, never an
empty inventory. Use `spec.scope: user` for explicitly user-scoped installations
and your user crontab instead. Run WOK as your normal user, not `sudo wok`.

`apply` adopts already-installed declared tools. Removing an adopted or installed
tool from the configuration uninstalls it on the next apply; tools never declared
and adopted by this CLI are not removed. Local ownership state lives under
`$XDG_STATE_HOME/system-setup` (or `~/.local/state/system-setup`). The state is
specific to the absolute configuration directory. Back it up alongside the
configuration; moving the configuration requires moving its state file to the
new path's ID as well. Review `plan` before applying.

### Install hooks

Tools and APT packages support optional per-name `spec.hooks` entries. Each
`beforeInstall` and `afterInstall` value is an ordered list of Bash command
strings:

```yaml
spec:
  scope: system
  items: [uidmap]
  hooks:
    uidmap:
      afterInstall:
        - chmod u+s /usr/local/bin/newuidmap /usr/local/bin/newgidmap
```

Use `packages` instead of `items` for `APTPackages`. Hooks run only when WOK
installs a missing declared item, in this order: all `beforeInstall` commands,
the Uniget or APT installer, then all `afterInstall` commands. Adopting an
already-installed item and later upgrades do not run hooks. Commands use the
installer's scope: Uniget system installations and APT hooks run through the
same non-interactive sudo handling; user-scope hooks run as the user.

A failed command stops apply immediately; WOK does not roll back earlier
commands or the installer. After a successful install with failed after-install
hooks, the next apply retries only those hooks. Review hook commands like any
other privileged script, and keep them idempotent.

The bundled `uidmap` after-install hook sets the setuid bit required by
rootless container tools on Uniget's `newuidmap` and `newgidmap` binaries.
The `docker` hook installs `nftables` (including one `apt-get update`), creates
the `docker` group, exposes Uniget's unit files with `ln -sfn`, and enables
`docker.socket`. It adds the invoking sudo user to `docker`; log out and back in
before using that membership. Never run `systemctl disable docker.service` with
these symlinks: it removes the service link needed by `docker.socket`.

The managed Uniget upgrade cron block is isolated from other crontab entries.
System scope manages root's crontab; user scope manages your crontab.
Uniget upgrades all installed tools in that scope, including tools not managed by this CLI. The optional `selfUpgrade`
schedule should only be set when the Uniget executable is writable by the cron
user. Removing or disabling the cron setting removes that block on apply.

## APT packages

An `APTPackages` resource declares system package names under `spec.packages`.
`wok plan` reports installed packages to adopt, missing packages to install, and
managed packages removed from the declaration. Review the plan before running
`wok apply`; APT installation requires `sudo -v`. WOK uses the existing package
indexes and never runs `apt-get update`, upgrades every package, or removes a
package. Removing a name from YAML only forgets WOK ownership and leaves the
package installed. Uninstall manually with `apt` when desired.

The bundled `config/packages.yaml` declares `nano`, `tree`, and `vim`,
matching the documented workstation package setup.

## Bash

Add a line to `~/.bashrc`, substituting absolute paths to the binary and
configuration directory:

```bash
eval "$(/absolute/path/to/wok --config /absolute/path/to/config shell init bash)"
```

Shell settings and aliases are read when this line runs, not by `apply`.
Re-evaluate it in an existing shell to update or remove aliases managed by a
previous initialization. The aliases migrated so far are `gc`, `gs`, `ga`,
`gp`, `gg`, `gd`, `k`, `kevents`, `ks`, and `p`. Replacing legacy shell startup
is manual: do not load both configurations unless their overlapping aliases
and prompt are intended.
`WOK_CONFIG` or `--config` selects another configuration directory.
The API group, legacy `SETUP_CONFIG`, and existing `system-setup` ownership state
paths remain unchanged for compatibility. Previously built `setup` binaries
can be rebuilt from the same source while migrating your startup line to `wok`.
`WOK_CONFIG` takes precedence over `SETUP_CONFIG`; `--config` overrides both.

The Kubernetes resource configures Kubernetes shell integration. It builds
`KUBECONFIG` from non-hidden regular files in `~/.kube`, excluding `.aes`
files, in filename order. This order affects which duplicate contexts take
precedence; review it before using kubectl. Paths containing `:` are skipped
with a warning. A missing or empty directory leaves `KUBECONFIG` unchanged.
`kuberc` is resolved relative to the Kubernetes YAML, and `KUBE_EDITOR` is set
declaratively. Interactive Bash loads kubectl and `ks` completions when
available. Reload shell initialization after adding or removing kubeconfigs.
No kubeconfig contents are changed or fetched.

The bundled tools include Uniget's standalone `krew` executable. Bootstrap its
kubectl plugin integration once, then install plugins such as KubeVirt's
`virtctl` client:

```bash
krew install krew
export PATH="${KREW_ROOT:-$HOME/.krew}/bin:$PATH"
kubectl krew install virt
kubectl virt version --client
```

Add the `export` line to `~/.bashrc` or `~/.zshrc` and start a new shell for a
persistent `PATH`. Krew installs and upgrades plugins below `~/.krew`, separate
from WOK's Uniget inventory and upgrade cron; removing `krew` from `Tools` does
not remove those plugins. Prefer this supported flow to symlinking plugin files
or downloading `virtctl` manually.

The bundled [kuberc](kuberc) provides `getn` for nodes and the all-namespaces
`brokenpods`, `pendingpods`, and `failedpods` aliases. `brokenpods` uses the
server-side selector `status.phase!=Running,status.phase!=Succeeded`; it is not
the old grep pipeline and cannot match every container error in a Running pod.

### Sofka views

The Kubernetes resource's `spec.sofkaConfig: sofka/config.toml` exports
`SOFKA_CONFIG_DIR` for [config/sofka/config.toml](config/sofka/config.toml),
resolved relative to `kubernetes.yaml`.
The configuration provides a troubleshooting workspace (`Ctrl-W`, then Tab),
bookmarks for CrashLoopBackOff, image errors, failed and pending pods, and a
first-container image layout. Open bookmarks from the `:` palette, or run
`sofka --bookmark "CrashLoopBackOff"`. The image layout is also available with
`:pods -o images`. These views do not change the current context or enable
writes automatically; normal Sofka read-only controls still apply.

### Experiment navigation with try

The Shell resource's `spec.tryDirectory` enables the installed
[jtnovellis/try](https://github.com/jtnovellis/try) shell integration.
The bundled configuration uses `~/src/tries`; `try` then provides its fuzzy
experiment picker and dated directory creation. The integration locates `try`
on `PATH`, falling back to `~/.local/bin/try`. No separate `try init` line is
needed in `.bashrc`. The CLI only emits
`try init <directory>` integration and does not install `try`, edit your
startup files, or create experiment directories itself. If the binary is
missing, initialization prints a diagnostic. Removing `tryDirectory` and
reloading the generated shell setup removes the function managed by it.

### Starship prompt

With `Prompt.spec.type: starship`, `Prompt.spec.config: starship.toml` makes shell
initialization export `STARSHIP_CONFIG` as the file beside `prompt.yaml`. Edit
[config/starship.toml](config/starship.toml) directly to customize the prompt;
WOK never generates or overwrites it. Reload shell initialization after changing
the path. TOML changes affect subsequent prompts. Removing the setting restores
Starship's normal configuration lookup on the next shell initialization.

### Repository navigation with cdr

The Shell resource's `spec.reposDirectory` enables `cdr`. The bundled setting
is `~/repos`. Run `cdr https://github.com/owner/project` or
`cdr git@github.com:owner/project` to enter
`~/repos/github.com/owner/project`. Missing repositories are cloned using the
original URL; existing directories are entered without invoking Git. A failed
clone leaves your current directory unchanged. Remove the setting and reload
shell initialization to remove the function.

The shell integration is generated entirely from the declared resources. It
does not source legacy startup helpers or modify existing kubeconfig files.
The vault commands below manage only the mount status/unlock/lock lifecycle;
they do not automatically export environment secrets.

## Vault

`wok vault status`, `unlock`, and `lock` operate on the configured existing
gocryptfs vault. To create a fresh vault instead, run `wok vault init` from an
interactive terminal. It accepts only absent or empty private directories,
never replaces existing data, and sets up the mount, software identity, and
default recipient. gocryptfs handles password entry directly; securely save
its recovery information and back up the encrypted directory.
Unlock requires an existing `gocryptfs.conf` and refuses to
cover a nonempty directory. No secrets are automatically exported and no vault
is initialized or deleted by `apply`. The configured encrypted and mount paths
must be distinct and non-overlapping, including after resolving existing
symlinks. The commands recognize a gocryptfs mount, but cannot prove that a
pre-existing mount uses the configured encrypted directory; verify its source
independently. Passage and its identity remain unchanged. Removing the Vault
resource removes access through this CLI, not the encrypted data. The legacy
secrets startup helper could unlock the vault and automatically load `.env`
secrets into the shell; the new integration never automatically exports secrets.
With `spec.unlockOnShellInit: true` (enabled in the bundled Vault resource), the
first interactive terminal after reboot runs `vault ensure` and prompts for the
gocryptfs password. Later terminals reuse the unlocked mount without prompting.
The password is not saved. Unlock/lock operations are serialized so simultaneous
terminal startups do not launch competing prompts. An explicit lock or an
unexpected unmount means the next interactive terminal prompts again.
Non-interactive shells never trigger automatic unlock. Set the option to
`false` to keep unlocking fully manual.
With `spec.passage.shellIntegration: true` (enabled in the bundled resource),
the generated Bash setup routes `pass` and `passage` through the mount-checked
WOK wrapper; the default `p` alias follows that route too. This prevents falling
back to the old `~/.passage/store` or writing into an unmounted directory.
Reload shell initialization after changing this setting. Setting it to false
and reloading removes the managed aliases. Outside this shell integration,
direct executables still use their own environment and default paths; no old
password store is changed or deleted.

### Secrets CLI

After unlocking, initialize your current shell once and use Passage directly:

```bash
eval "$(./wok shell init bash)"
passage insert service
passage show service
p ls
```

For an already provisioned YubiKey, connect it and register it once, then select
hardware for an individual new password:

```bash
./wok vault yubikey add
./wok vault insert admin --yubikey
passage show admin
```

Registration verifies a challenge and may prompt for PIN and touch; it never
provisions or overwrites a YubiKey. If multiple identities are available, use
`--slot` and/or `--serial` to select one. An exported identity can also be
registered with `wok vault yubikey add FILE --recipient PUBLIC_RECIPIENT`.
Hardware insert refuses existing names.
When multiple YubiKeys are registered, Passage tries connected keys first and
keeps other registered keys as fallbacks.
For scripts, `--stdin` explicitly reads the complete value; don't put passwords
in command arguments. Real-device verification is still required.

To prevent accidental downgrades, the managed Passage wrapper rejects
overwrites and encryption-changing commands (`edit`, `generate`, `mv`, `cp`,
and `init`). It leaves ordinary inserts, showing, listing, and removal to
Passage. Running the Passage executable outside the managed shell bypasses
these checks.

Run `wok vault doctor` for read-only readiness
checks. It reports missing executables, the existing gocryptfs configuration,
mount state, and declared policies. With an unlocked mount it checks store
metadata and identity-file permissions, never identity contents. The YubiKey
plugin is required when a declared recipient uses it. Device presence,
PIN/touch configuration, recipient validity, and actual decryption are not
verified; a successful doctor run is not proof that a secret can be decrypted.
Missing prerequisites produce a nonzero exit status; nothing is installed.
The installed YubiKey plugin is also discovered under `~/.cargo/bin` when that
directory is absent from `PATH`; WOK passes the search path to age and Passage
without changing your shell environment.

Use `wok vault passage insert service` if shell integration is not loaded.
Passage's `show -c` retains its clipboard workflow.
This wrapper requires an unlocked gocryptfs mount and sets `PASSAGE_DIR` to
`<mountDir>/store` and `PASSAGE_IDENTITIES_FILE` to `<mountDir>/identities`
(or a temporary reordered copy there while a command runs).
Inherited recipient overrides are removed so they cannot bypass collection
policies, and `PASSAGE_AGE` is pinned to the installed `age` command.
The raw Passage wrapper does not initialize Passage or generate identities.
Passage must already be installed; this CLI does not install it on demand.

Registration encrypts a random challenge and requires that specific imported
identity to decrypt it, which may prompt for PIN/touch. Only after successful
verification is the identity appended, without replacing existing keys.
This proves identity/recipient matching, not that the hardware's touch policy
is `always`; configure and verify the device policy with the plugin itself.
Hybrid PQ recipients (`age1tagpq1...`) require this proof; their prefix alone
is not treated as hardware custody. The association is recorded as a comment
in the private identities file; back it up with the encrypted vault.

New encryption enforces age's PQ requirement. Legacy decryption is permitted
with age's `ALLOW_ONLY_DECRYPT`; it cannot enable new legacy encryption.
Current hybrid YubiKey PQ is not native PQ hardware: a quantum attacker with
device and PIN can bypass touch to extract the PQ component.
Old copied ciphertext cannot be secured retroactively.

The mount check verifies the filesystem type, not the encrypted source of a
pre-existing gocryptfs mount; independently verify its source before use.

## Development

See [development, releases, and security](DEVELOPMENT.md).
