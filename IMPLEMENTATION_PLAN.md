# WOK implementation plan

**Implementation resumed after approval, then simplified on request.**
The global Bubble Tea resource TUI reuses existing CLI commands and one shared
sudo runner for system Uniget and root crontab. Public Access declarations are
edited explicitly rather than through an additional setup engine.
[WOK_SPEC.md](WOK_SPEC.md) defines the product requirements, k9s/sofka-style
interaction model, safety constraints, and acceptance criteria. The work notes
below describe the prototype and must not be read as a completed product plan.

## Goal

WOK means Workstation Orchestration Kit; Cyberpunk Kitchen is the visual theme.
Use `wok` as the executable name while retaining existing configuration and state
paths. `WOK_CONFIG` takes precedence over the compatible `SETUP_CONFIG` variable.

Extend the existing workstation CLI into a safe, useful front end for the
current gocryptfs + Passage setup. Use Passage and age for cryptography rather
than implementing a password store or encryption format in this repository.

## Architecture decisions

- Keep gocryptfs as the encrypted-at-rest outer vault.
- Keep Passage as the password-store interface and age as its encryption
  backend.
- Use Passage's nearest `.age-recipients` file to select recipients by
  directory. A protected collection can therefore use a YubiKey recipient
  without forcing every password to require that key.
- Put YubiKey identity material in Passage's configured identities file and
  keep recipient identifiers (public data) in policy files.
- Policy changes affect future Passage writes; they do not re-encrypt existing
  entries. Never imply that changing a policy has migrated existing secrets.
- Unlock the outer gocryptfs vault on first interactive shell startup after
  reboot, then reuse the mounted vault. Never save its password or automatically
  export secrets. YubiKey recipients apply only to selected Passage collections.
- Build the interactive interface with Bubble Tea and Lip Gloss, using one
  shared table/navigation model and existing CLI operations.
- Keep the architecture model in LikeC4 source files and validate it with the
  official LikeC4 CLI.
- Add CodeGraph as a local VS Code MCP server, but do not initialize or index
  `.codegraph/` automatically. Indexing remains an explicit choice.

## Phases

1. **Document and model the architecture**
   - Add this implementation plan.
   - Add a LikeC4 model showing the Go CLI, declarative YAML, gocryptfs,
     Passage, age, the YubiKey plugin, and the local CodeGraph MCP tooling.
   - Validate using the user-installed LikeC4 CLI; tool installation is manual.

2. **Make Passage recipient policies manageable**
   - Extend the Vault resource with named relative collection policies and
     age recipients.
   - Add `wok vault policy plan` and `wok vault policy apply`.
   - Require the configured gocryptfs mount to be unlocked before writing
     `.age-recipients`; reject paths that escape the Passage store.
   - Write policy files atomically with restrictive permissions. Refuse policy
     replacement or new policies above existing entries: explicit migration
     must address existing ciphertext. Do not remove old policy files or
     rewrite secret entries implicitly.

3. **Add the vault TUI**
   - Add `wok vault tui`, with status, unlock/lock, recipient-policy preview
     and apply, and Passage entry-name browsing.
   - Keep secret values out of the dashboard. Reveal/copy/insert remain explicit
     Passage commands through `wok vault passage`.
   - Keep all existing non-interactive commands available for scripts.
   - Provide `vault doctor` and a dashboard shortcut for read-only dependency,
     filesystem, and policy readiness diagnostics. Do not execute plugins,
     inspect identity contents, or claim to verify hardware/decryption.
   - Add guided collection selection for password insertion and verified
     migration copies; leave password prompting to Passage.

4. **Wire CodeGraph MCP**
   - Add the local CodeGraph MCP configuration for VS Code/Copilot.
   - Do not run `codegraph init` or create an index as part of setup.

5. **Integrate experiment navigation**
   - Reuse the user-installed `jtnovellis/try` binary, not a local reimplementation.
   - Let `Shell.spec.tryDirectory` select the experiment directory and enable
     its Bash integration.
   - Quote paths literally, report a missing binary, and remove the managed
     function when the setting is removed and shell initialization is reloaded.
   - Do not install tools, modify shell startup files, or create experiments.

6. **Complete the software/hardware secret workflow**
   - Add software identity creation that retains existing hardware identities,
     refuses repeat software setup, and prints only the public recipient.
   - Register an exported YubiKey identity only after an encrypt/decrypt challenge
     verifies that it matches the supplied recipient. Never provision a device.
   - Add guarded insert/show commands selecting a declared collection and an
     explicit software or YubiKey protection requirement.
   - Migrate only by explicit command: verify exact destination plaintext,
     retain the original on failure, and require `--remove-source` for removal.
   - Keep identity files private and atomically updated. Never write plaintext
     passwords to temporary files or log them.

7. **Initialize a fresh outer vault explicitly**
   - Add `wok vault init`, prompting through gocryptfs in the user's terminal.
   - Accept only absent or empty private encrypted/mount directories.
   - Never overwrite an existing vault or reset it after a failed attempt.
   - Verify the configuration was created, then leave the vault locked.
   - Discover Cargo-installed YubiKey plugins for child processes without
     modifying the user's shell or installing anything.

## Verification

- Run Go formatting, focused Go tests, `go test ./...`, and `go vet ./...`.
- Validate the bundled YAML configuration and generated shell syntax.
- Validate the LikeC4 model using the user-installed CLI:
  `likec4 validate architecture/likec4`.
- Confirm MCP configuration syntax and document that CodeGraph needs an index
  before graph queries can return project results.

## Current implementation boundary

The policy commands, identity setup, guarded secret workflows, mount-checked
Passage wrapper, and terminal dashboard are implemented. Shell initialization
can ensure the vault is unlocked, prompting
only when no mount exists; concurrent startups are serialized. Identity
creation/registration and verified entry migration require explicit commands.
YubiKey provisioning, PIN/touch policies, and real-device validation require the
operator. No secrets, identity private keys, or device configuration
belong in this repository.
