---
title: Vault
weight: 8
---

An optional `Vault` resource manages a [gocryptfs](https://nuetzlich.github.io/gocryptfs/) mount with [Passage](https://github.com/FiloSottile/passage)/age secrets. Start from `examples/vault.yaml` in the wok repository, review its paths and add your own recipients. Never commit identities, passwords or decrypted secrets.

## Lifecycle

```bash
wok vault status | unlock | lock
wok vault init      # interactive terminal only
wok vault list      # secret names, no decryption
wok vault doctor
```

- `init` accepts only absent or empty private directories, never replaces data, and sets up mount, software identity and default recipient. gocryptfs prompts for the password itself; save its recovery information and back up the encrypted directory.
- `unlock` needs an existing `gocryptfs.conf` and refuses to cover a nonempty directory.
- Encrypted and mount paths must be distinct and non-overlapping (symlinks resolved). wok recognizes a gocryptfs mount by filesystem type but cannot prove a pre-existing mount uses the configured directory; verify independently.
- `apply` never initializes or deletes a vault. Removing the resource removes access via wok, not the data.

## Unlock on shell init

With `spec.unlockOnShellInit: true`, the first interactive terminal after reboot runs `vault ensure` (a hidden command) and prompts for the password. Later terminals reuse the mount. The password is not saved; operations are serialized so simultaneous terminals do not compete. Non-interactive shells never unlock. Secrets are never exported automatically.

## Passage wrapper

With `spec.passage.shellIntegration: true`, `pass` and `passage` (and the `p` alias) route through a mount-checked wrapper, avoiding the old `~/.passage/store` or an unmounted directory. Without shell integration use `wok vault passage ...`. The wrapper requires an unlocked mount, sets `PASSAGE_DIR` to `<mountDir>/store` and `PASSAGE_IDENTITIES_FILE` to `<mountDir>/identities`, removes inherited recipient overrides, and sets `PASSAGE_AGE` to bare `age`, resolved from `PATH`. Passage must be installed already. To prevent downgrades it rejects overwrites and `edit`, `generate`, `mv`/`move`, `rename`, `cp`/`copy`, `init` and `git`. Running Passage outside the managed shell bypasses these checks.

```bash
eval "$(wok shell init bash)"
passage insert service
passage show service
```

`wok vault secret`, `wok vault identity` and `wok vault policy` (preview/create recipient policies; never re-encrypts entries) exist but are hidden commands and do not appear in `--help` listings.

## YubiKey

```bash
wok vault yubikey add            # register once
wok vault insert admin --yubikey
```

Registration encrypts a random challenge and requires the identity to decrypt it (may prompt PIN/touch) before appending it; it never provisions or overwrites a key. Use `--slot`/`--serial` to choose among several, or `wok vault yubikey add FILE --recipient PUBLIC_RECIPIENT` for an exported identity (also `wok vault identity register-yubikey`). Hardware insert refuses existing names. With several registered keys, connected ones are tried first. `--stdin` reads a value from stdin; never put passwords in arguments. This does not prove the touch policy is `always`; verify with the plugin. Hybrid PQ recipients (`age1tagpq1...`) require the proof. `wok vault identity create` adds a software age identity and prints only the public recipient.

New encryption enforces age's PQ requirement; legacy decryption is allowed via `ALLOW_ONLY_DECRYPT` only. Hybrid YubiKey PQ is not native PQ hardware. Old copied ciphertext cannot be secured retroactively.

## Doctor

`wok vault doctor` is read-only: it checks executables, gocryptfs config, mount state, declared policies and (when unlocked) store metadata and identity-file permissions, never identity contents. A nonzero exit means missing prerequisites. It does not verify device presence, PIN/touch, recipient validity or actual decryption. The YubiKey plugin is also looked up in `~/.cargo/bin`.
