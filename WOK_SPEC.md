# WOK - product requirements and interaction specification

Status: **CLI-first implementation; hardware verification requires the operator.** The CLI contract below
supersedes conflicting commands, collections, and TUI-first requirements in
the historical material that follows. Do not work on the TUI until the CLI is
ready; a TUI is not a prerequisite.

## CLI contract

WOK manages a workstation declaratively: tools, shell settings, aliases, and
an encrypted vault. It uses Uniget for tools and gocryptfs, Passage, age, and
an optional YubiKey for secrets. It is not a standalone password manager.

The existing [.secrets.env](.secrets.env) is the baseline: initialize and unlock
gocryptfs, create an age identity, then use Passage directly (`p` is an alias).
On later interactive shell startups, reuse an unlocked mount or prompt once.
The new implementation should preserve that simple workflow rather than wrap
every Passage feature or require access-policy administration.

```text
wok status                   # workstation readiness
wok plan                     # preview declarative tool/APT/cron changes
wok apply                    # apply after review
wok shell init bash          # shell setup for eval

wok vault status             # locked/unlocked and readiness
wok vault init               # one-time setup: filesystem, mount, software identity
wok vault unlock
wok vault lock
wok vault insert NAME --yubikey  # additional hardware protection for this entry
wok vault yubikey add        # register an existing device; never provision it

passage ls                   # normal password-store workflow
passage insert NAME          # normal software-protected password
passage show NAME            # works for both software and hardware entries
p ls                         # p is the Passage alias
```

`wok --help` explains the workstation commands; `wok` shows help. There are no
bare top-level password commands. Passage remains the primary interface for
day-to-day secrets; WOK adds only the hardware operation Passage cannot express
per entry directly. `NAME` may contain directories for organization, but
directory names do not select protection.

### Secret behavior

- Passage prompts for values without echoing or putting them in arguments.
  WOK's hardware insert also prompts securely; `--stdin` explicitly reads the
  complete value for scripts. Hardware insert refuses existing names.
- Passage's default is software protection. `--yubikey` selects previously
  registered hardware for that entry alone. Missing/unverified hardware fails
  with a clear setup instruction; never fall back to software.
- Passage show decrypts using the available identities; no caller-supplied
  protection or collection is required. WOK does not replace Passage's
  familiar listing, show, copy, editing, or removal commands unnecessarily.
- The result remains a normal Passage-compatible `NAME.age` file. No plaintext
  temporary files, secret values in logs, or automatic credential deletion.
  Secret buffers can only be cleared on a best-effort basis.
- New writes require PQ-capable recipients. Legacy ciphertext can be read for
  migration without enabling legacy encryption. Hardware registration verifies
  the identity and recipient with a challenge; never provision or overwrite a
  YubiKey. Real-device verification requires the operator.

### Configuration and compatibility

- Keep independent `config.wachter.sh/v1alpha1` YAML resources. Public software
  and registered YubiKey recipients are declared separately, not by directory;
  no passwords or private keys belong in YAML. Explicit setup may update the
  relevant YAML after showing what will change. Saving and applying workstation
  changes remain separate.
- Preserve the existing encrypted vault, identity, default recipient, and
  existing Passage entries. No automatic import, re-encryption, deletion, or
  weakening of existing data.
- Managed `pass`/`passage` commands must not accidentally rewrite a
  YubiKey-protected entry using the software default. Route supported writes
  through the same safe per-entry operations; reject unsupported writes with
  an actionable error. Direct executables outside WOK's shell integration are
  outside WOK's control.
- System Uniget and root crontab use the same explicit sudo handling. Plan
  distinguishes installed, adopted, installed-by-WOK, and removed managed
  tools; it never removes unmanaged tools. Prompt for authentication only in
  an interactive terminal and report failures.
- An independent `APTPackages` resource declares `spec.packages`. Apply may
  install missing declared packages after review. Removing a declaration only
  forgets WOK ownership; it never uninstalls a package or its dependencies.
  WOK does not refresh package indexes or perform unattended APT upgrades.
- Both resources support per-name `spec.hooks.NAME.beforeInstall` and
  `afterInstall` ordered Bash command lists. They run only for missing-item
  installation, immediately before and after the installer; adoption and
  upgrades never run them. They inherit installer privileges, stop on failure,
  and do not roll back. An after-install failure leaves resumable state so the
  next apply retries only after-install hooks, never the installer or
  before-install hooks. Hook names must refer to declared items and empty
  commands are invalid. Plans must display every command before execution.

### Acceptance

Test one-time setup, repeated shell initialization, direct Passage insert/show,
per-entry hardware insert and fail-closed behavior, shell routing, and real-device
PIN/touch operation. A test double is not evidence that a YubiKey works. Verify
the built binary accepts bundled YAML and never exposes a value in arguments,
diagnostics, or temporary plaintext files.

---

## Historical design (superseded where it conflicts with the CLI contract)

## 1. Product

WOK means **Workstation Orchestration Kit**.

WOK is one declarative workstation-management CLI with a full-screen,
keyboard-first TUI inspired by k9s and sofka. It is not a password-manager menu
with unrelated commands bolted on.

The TUI is the main interactive interface. Equivalent CLI commands remain
available for scripting and troubleshooting.

### Goals

- Start using the configured workstation with one shell initialization line.
- Inspect and manage tools, shell settings, aliases, and secrets in one UI.
- Keep intended setup in reviewable, version-controlled YAML.
- Make current state, proposed changes, and failures immediately understandable.
- Unlock the outer encrypted vault once after reboot; require a YubiKey only
  for selected secrets.

### Not in the first release

- A new cryptographic format or custom encryption implementation.
- An OpenBao deployment, team secret-sharing service, or remote control plane.
- Automatic installation of developer tooling by the coding assistant.
- Automatic YubiKey provisioning, slot overwrites, or PIN/touch-policy changes.
- Migration or deletion of old password stores without an explicit user action.
- Git, gh, glab, AWS, or Kubernetes application configuration beyond existing
  supported resources. Those need their own later resource specifications.

## 2. Configuration and ownership

- Retain `apiVersion: config.wachter.sh/v1alpha1`.
- Keep separate `Tools`, `Shell`, `Aliases`, and `Vault` resources.
- Allow multiple `Aliases` files. Reject ambiguous duplicates and unknown fields.
- Desired state comes from YAML; effective state is inspected from the system.
- TUI edits must save to the relevant YAML resource, not hidden UI-only state.
- Saving a declaration and applying system changes are distinct operations.
- Every operation must identify the configuration directory it is using.
- Removing a managed tool declaration proposes removal of that owned tool.
  Never remove unmanaged tools.
- Removing vault configuration must never delete encrypted data or identities.
- Removing or changing recipient configuration must not silently change existing
  ciphertext or weaken protection.
- Keep existing ownership-state paths and `SETUP_CONFIG` compatibility.
  `--config` overrides `WOK_CONFIG`, which overrides `SETUP_CONFIG`.

## 3. Global TUI contract

### Entry point

- `wok` opens the TUI in an interactive terminal.
- `wok tui` explicitly opens the same application.
- `wok --help` displays CLI help without starting the TUI.
- Non-interactive `wok` displays help; it must not enter raw terminal mode.
- `wok vault tui` may remain a compatibility shortcut that opens WOK on Vault.

### Resource views

| View | Purpose | Primary columns |
| --- | --- | --- |
| Overview | Readiness, outstanding changes, next useful action | Area, state, pending changes |
| Tools | Declared versus installed tools | Name, desired, installed version, planned action |
| Shell | Prompt and shell integrations | Setting, declared value, availability, effective state |
| Aliases | Searchable merged aliases with source ownership | Name, command, source file |
| Vault | Mount state, identity readiness, collections | Collection, protection, readiness, entries |
| Secrets | Entries in the selected configured vault | Name, collection, declared protection |
| Changes | Explicit preview of requested changes | Operation, target, impact, result |
| Activity | Results and diagnostic details for user actions | Time, action, result |

Installed and latest tool versions are different facts. Do not fetch the
internet on every render or claim that an installed version is current.

### Layout

- Use the terminal as an application, not an ASCII-bordered command menu.
- Compact header: WOK, current view, configuration context, relevant status.
- Main area: selectable table or focused form.
- Footer: context-specific shortcuts and a concise status/error message.
- Details, help, and confirmations use panels or overlays.
- Resize cleanly and scroll tables to keep the selection visible.
- Small terminals show a usable reduced layout, not clipped controls.
- Expensive inspection runs outside rendering; refreshing must not freeze input.

### Navigation

| Key | Behavior |
| --- | --- |
| Up/Down or `j`/`k` | Move selection |
| Enter | Open details or the selected resource |
| Esc | Cancel the current interaction or return to its parent |
| `/` | Filter the current table |
| `:` | Open the resource/command selector |
| `Tab` / `Shift-Tab` | Change focused pane or form field |
| `r` | Refresh the current view |
| `?` | Show help for the current context |
| `q` | Return from a nested view; quit from the top level |
| Ctrl-C | Cancel an active operation or exit cleanly |

The selector accepts names such as `tools`, `shell`, `aliases`, `vault`,
`secrets`, `changes`, and `activity`. Actions must also be discoverable without
memorizing these names.

### Visual direction

- Dense, readable resource tables and restrained accents, like k9s/sofka.
- Cyberpunk Kitchen is a visual theme, not repeated product copy.
- Use the supplied WOK artwork on an optional welcome/about screen when it fits.
  Never make users scroll past it to reach their work.
- No persistent slogans, giant ornamental frame, or cryptography disclaimers
  covering the main workspace.
- Respect `NO_COLOR`; never rely on color alone to communicate state.

## 4. Core workflows

### First run

1. Validate configuration and show readiness for each area.
2. Show missing binaries with the exact functionality they block.
3. Offer the next relevant setup action, not an opaque command menu.
4. Do not install anything as a side effect of viewing readiness.
5. Once ready, show the selected resource view without setup prompts on each run.

### Tools

1. Inspect declared and installed tools using Uniget.
2. Show install, adopt, remove, and no-change states distinctly.
3. Review a proposed change set before applying it.
4. Confirm removals, run operations with visible progress, and retain errors.
5. Refresh installed state and ownership after completion.

System-scope commands use a shared `sudo -n` runner after explicit `sudo -v`
authorization (also available with `S` in the TUI). Inventory and root crontab
inspection use the same scope as installation. Cron management must clearly state
which tools its update command affects, including any unmanaged installed tools.

### Shell and aliases

1. Show effective settings, missing executables, and owning YAML files.
2. Provide editing with validation and an explicit save action.
3. Explain that a child process cannot change an already running parent shell.
4. Show the exact initialization/reload line needed to activate changes.
5. Keep initialization safe to run repeatedly.

The user's `.bashrc` needs one initialization line using the absolute WOK binary
and configuration paths. Do not silently rewrite `.bashrc`.

When WOK's Passage shell integration is enabled, `pass` and `passage` must route
to the configured WOK store; the default `p` alias follows that route.
They must not silently fall back to `~/.passage/store`.

### Vault lifecycle

- The first interactive shell after reboot prompts to unlock gocryptfs.
- Later shells reuse that mount without another prompt or saved password.
- Concurrent startups must not prompt or mount twice.
- Explicit locking or an unexpected unmount requires a new unlock.
- Non-interactive shell initialization must never prompt. `Shell.spec.starshipConfig`
  optionally points to an editable TOML file relative to the Shell YAML. Export
  its absolute path as `STARSHIP_CONFIG`; never copy or rewrite it. Removing the
  setting restores normal Starship configuration lookup. `Shell.spec.sofkaConfig`
  optionally points to an editable Sofka config file relative to the Shell YAML;
  export its absolute parent directory as `SOFKA_CONFIG_DIR`. Missing files warn
  without replacing an existing setting. Never copy or rewrite the config.
  `Shell.spec.reposDirectory`
  optionally defines a `cdr GIT_URL` function. It maps HTTPS, SSH, and scp-style
  Git URLs below that directory, clones missing repositories using the original
  URL, and enters existing directories without Git. Paths must be quoted and
  traversal rejected; failed clones leave the current directory unchanged.
- An explicitly requested new vault can be initialized only in absent or empty,
  private directories. Existing data is never replaced.
- Failure to unlock blocks secret operations; it must not expose an unencrypted
  fallback store.
- Clearly distinguish locked, unlocked, unavailable, and misconfigured states.
- A filesystem-type check alone must not be presented as proof of mount-source
  identity. Record that limitation in details rather than every table row.

### Secrets: ordinary versus YubiKey-protected

Ordinary entries must be usable after the outer vault unlock without hardware.
Selected entries additionally require a configured YubiKey identity.

1. Browse secret names directly from the configured store without decrypting.
2. A new empty store shows an empty state and setup/add actions, not a failure.
3. Add a secret by entering a name and choosing a ready collection/protection.
4. Delegate hidden password entry and encryption to supported tools.
5. Reveal or copy only through an explicit action.
6. Never show secret values in tables, activity, errors, or command arguments.
7. Canceling a reveal clears its display; returning to the list must not retain
   the revealed value in a visible status message.
8. Clipboard operations report missing clipboard support and retain upstream
   timeout behavior; they must not pretend to succeed.

An unready collection must explain why and offer its setup path. Users should
not need to understand `.age-recipients` to add their first password.

### Access settings

Use the user-facing term **Access**, not "policy plan" in the main UI.

- A collection's recipients determine who can decrypt newly encrypted entries.
- Show ordinary versus hardware-required collections clearly.
- Preview displays the access changes before they are applied.
- Explain that age recipients are alternatives, not factors that must all
  cooperate: adding a software recipient permits software-only decryption.
- Existing ciphertext does not change just because recipient YAML changes.
- Changes affecting existing entries must lead to an explicit migration flow,
  not silent replacement or an unexplained dead end.
- A public recipient prefix alone is not proof of hardware custody. Hardware
  registration must verify the association with an actual YubiKey identity.

### Migration

1. Select the source and destination protection.
2. Explain whether the source will be retained or removed.
3. Encrypt the destination, decrypt it, and compare exact plaintext bytes.
4. Retain the source on verification failure.
5. Require explicit permission before removing the source after verification.
6. Never claim that file removal erases backups/history or revokes credentials.
7. Never write plaintext password temporary files.

## 5. Cryptography and post-quantum requirements

- Continue to use gocryptfs, Passage, age, and age-plugin-yubikey.
- Generate native post-quantum software identities (`age1pq1...`) for new setup.
- Support YubiKey 0.6 hybrid PQ recipients (`age1tagpq1...`) and verify imported
  identities with a challenge before registering them.
- Do not mistake every tagged PQ recipient for a YubiKey just from its prefix.
- Reject new legacy non-PQ encryption by default while retaining an explicit
  migration path that can decrypt legacy entries.
- Do not suppress age's PQ warnings.
- Distinguish hardware custody, PQ protection, and PIN/touch policy in details.
- Disclose that current hybrid YubiKey protection is not native PQ hardware:
  touch does not protect extraction of the PQ component against a quantum
  attacker with the device and PIN.
- Re-encryption cannot protect legacy ciphertext already copied by an attacker.
- Discover the Cargo-installed plugin for child processes without installing
  software or unexpectedly rewriting the user's shell environment.

Hybrid-recipient handling is implemented and simulated tests exercise association
verification. Do not label the complete hardware workflow PQ-ready until the
operator has verified registration, encryption, and decryption on the real device.

## 6. Errors, safety, and compatibility

- Do not hide subprocess failures behind successful-looking UI messages.
- Missing dependencies must block only affected functionality, not all views.
- Browsing names must not require a decryption identity or Passage's `tree`
  command. It must not follow symlinks outside the configured store.
- Setup, editing, application, and rendering are separate responsibilities.
- Keep the UI responsive to cancellation and restore terminal state on exit,
  failure, and handled termination signals.
- Delegate interactive password/PIN/touch prompts with correct terminal
  ownership; return to the same view afterward.
- Never show a completed action unless the expected system state was verified.
- Build and validate the runnable binary alongside schema changes before asking
  the user to retry; an already running process must be restarted to load it.
- Never delete old password stores or import their entries without consent.

## 7. Implementation boundary

Use a maintained event-driven TUI framework rather than extending the current
hand-written raw-terminal menu. Bubble Tea with Lip Gloss is the proposed fit
for this Go codebase. Final dependency selection belongs to the implementation
plan after approval; do not install tools now.

CLI commands and UI actions should call the same application operations.
Rendering must not execute commands or change the filesystem.
Keep dependency discovery, vault/store operations, and UI state independently
testable. Do not invent a generic plugin framework or rewrite working
cryptographic backends.

Maintain LikeC4 as architecture source. Update it when approved boundaries
change; keep CodeGraph MCP as development tooling, not a runtime dependency.

## 8. Acceptance criteria

The first usable release is accepted only when:

1. `wok` opens the resource-based TUI and all listed views are reachable without
   restarting the process or dropping into an unrelated command menu.
2. Tools, Shell, and Aliases are functional views, not placeholder links to Vault.
3. Filtering, selection, details, help, and back navigation behave consistently.
4. A fresh vault has a useful empty state; listing names works without an
   identity file, does not decrypt, and does not depend on `tree`.
5. One shell initialization line routes `pass`, `passage`, and default `p` to
   the configured WOK store and blocks use when locked.
6. Ordinary secrets work after first-shell unlock. A selected hardware-protected
   secret cannot be decrypted without the configured hardware identity.
7. PQ software encryption and real YubiKey hybrid-PQ registration/encryption/
   decryption are tested separately. Simulated hardware tests are not hardware
   evidence; final hardware checks require the operator.
8. Failed migration verification cannot remove the source; successful migration
   preserves exact multiline content.
9. No action exposes plaintext in logs or leaves the terminal unusable.
10. Tests cover relevant failure and empty states, not just successful rendering.
11. A pseudo-terminal test exercises the actual built executable, navigation,
    resize, action failures, cancellation, and terminal restoration.
12. The delivered executable accepts the bundled YAML. Instructions explicitly
    identify when an older running process needs restarting.

## 9. Delivery sequence after approval

1. Restore and verify a compatible CLI baseline; freeze the changing menu.
2. Establish the global application shell, routing, tables, filtering, and help.
3. Implement usable read-only Tools, Shell, Aliases, and Vault/Secrets views.
4. Add validated edits and explicit change-preview/apply workflows.
5. Finish guided vault/identity setup and protection-aware secret operations.
6. Complete PQ enforcement and hardware association, then obtain operator
   evidence for real-device behavior.
7. Verify the whole executable end to end; update LikeC4, onboarding, and the
   exact shell initialization instructions.
