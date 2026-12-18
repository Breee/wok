# WOK handover

## Direction

WOK (Workstation Orchestration Kit) is a declarative workstation CLI, not a
standalone password manager. The user wants a simple CLI and the existing
Passage workflow, with optional YubiKey protection for individual entries.
Do not work on the TUI until the CLI is ready. Do not introduce collections
or top-level password commands.

The CLI contract at the start of [WOK_SPEC.md](WOK_SPEC.md) supersedes its
historical sections. The user values concise communication and a usable result
over additional architecture or speculative features.

## Current state

- Tools and cron are configured declaratively through Uniget. The user's
  `wok plan` reported no tool or cron changes, confirming the previous apply.
  System scope requires sudo authentication.
- APT packages are declared in `config/packages.yaml`: nano, tree and vim.
  Installed packages are adopted; missing packages install only on reviewed
  `wok apply`. Removed declarations are forget-only and never uninstall packages.
  `dpkg-query` showed nano and tree installed and vim missing. The user removed
  the unwanted wslu declaration after apt could not locate it; no package changed.
- Tools and APTPackages support per-name beforeInstall/afterInstall Bash command
  lists. Missing installs run before hooks, installer, then after hooks; adopted
  and upgraded items run none. Failures stop without rollback. Successful installs
  with failed after hooks resume after hooks only. Undeclared incomplete installs
  are forgotten, not removed. The uidmap tool now declares an after-install hook
  that sets setuid bits on Uniget's newuidmap/newgidmap. Docker's hook updates
  APT indexes, installs nftables, creates the docker group, symlinks Uniget's
  units, enables docker.socket and adds SUDO_USER to docker. Never disable
  docker.service with this symlink layout. No live apply has run.
- Bash initialization generates configured aliases, Starship, fzf, zoxide,
  try and Passage integration. It does not modify `.bashrc`. Starship is now
  installed; the user installs their own tools. `spec.reposDirectory` enables
  `cdr`, which clones missing HTTPS/SSH Git repositories below `~/repos` and
  enters existing ones without Git. Legacy helpers are not sourced.
- Kubernetes shell settings in [config/shell.yaml](config/shell.yaml) build
  `KUBECONFIG` from non-hidden regular files in `~/.kube`, excluding `.aes`
  files, in filename order. Order affects duplicate-context precedence.
  Initialization sets `KUBERC` and `KUBE_EDITOR` and loads kubectl/kubeswitch
  completions in interactive Bash. It does not fetch or modify kubeconfigs.
  Kuberc provides getn plus server-side brokenpods/pendingpods/failedpods aliases;
  brokenpods excludes Running/Succeeded phases, not every container error. Shell
  spec.sofkaConfig exports SOFKA_CONFIG_DIR for the bundled troubleshooting
  workspace, five bookmarks and first-container image layout. Sofka offline
  validation reports no warnings. No cluster mutations or automatic writes.
- The legacy Kubernetes download/decryption helpers in
  [.k8s.env](.k8s.env) are not migrated. They involve registry credentials
  and encrypted files: inspect and agree on safe behavior before changing
  credentials, downloading, decrypting, or overwriting anything.
- The configured gocryptfs vault is unlocked and has a software Passage
  identity. Two YubiKey recipients are registered. `wok vault insert NAME
  --yubikey` encrypts a new entry to the registered hardware recipients;
  ordinary Passage inserts use the software recipient.
- WOK's Passage wrapper prefers connected YubiKey identities to avoid prompting
  for an absent registered key first. It preserves other identities as
  fallbacks. Managed Passage blocks operations that could silently rewrite a
  hardware-protected entry with software-only protection.
- A YubiKey PIV PIN was blocked during setup and recovered using its PUK.
  PIV, FIDO and OpenPGP PINs are distinct. Never guess PINs or reset PIV;
  check with the user before changing device credentials or provisioning.
  One separate Security Key NFC supports FIDO but not PIV and cannot be used
  with `age-plugin-yubikey`.

## Next steps

1. Continue the user's requested shell, aliases, prompt and kubeconfig work.
   Review the existing configuration and legacy helpers before deciding what
   remains; preserve the simple CLI and do not silently change shell startup.
2. Review and approve the APT plan (`sudo -v && ./wok plan`) before deciding
   whether to apply the declared vim installation. No APT upgrade, update,
   or removal behavior is desired.
3. Decide which legacy Git/Kubernetes helper workflows remain necessary. Do not
   migrate registry authentication, encrypted downloads, or kubeconfig rewrites
   without agreeing on safe behavior.
4. Confirm end-to-end hardware decryption with **each** registered YubiKey
   using a disposable entry and the operator's PIN/touch. Registration and
   automated tests are not proof that both keys can decrypt an entry. Never
   print or request real secret values.
5. Fresh vault initialization could not be fully verified in the prior
   environment because a disposable gocryptfs mount failed. Do not disturb
   the existing vault to test it.

Reload shell configuration with `eval "$(./wok shell init bash)"` from the
repository root. For a permanent setup, see [README.md](README.md); the user
should decide whether to update their shell startup.

## Verification and safety

The last implementation passed `go test ./...`, `go vet ./...`, configuration
validation and `bash -n` on generated shell output. `wok` and the compatibility
`setup` binary were rebuilt. These checks do not replace real-device testing.

The worktree is heavily dirty with modified, deleted and untracked files.
Preserve all existing changes; do not reset, delete or commit them without
the user's direction. Do not expose secrets, change live infrastructure, or
install tools automatically. The user wants explicit reporting of blockers.
