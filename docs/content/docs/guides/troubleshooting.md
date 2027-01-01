---
title: Troubleshooting
weight: 3
---

**Sudo errors during plan/apply.** wok uses `sudo -n`; run `sudo -v` first and do not run `sudo wok`.

**Tools unexpectedly removed.** Removing a declared, adopted tool uninstalls it. Review `plan`; check the ownership state matches the config path (moving the config changes its ID).

**Aliases/prompt not updated.** Shell settings are read at shell init, not `apply`; re-evaluate the `eval` line.

**`try`/`cdr` missing.** Set `tryDirectory` / `reposDirectory` in `Shell`, reload shell init.

**No logo in the `try` picker.** The terminal is too small, or a query is typed. Truecolor art needs `COLORTERM=truecolor` and a UTF-8 locale.

**Swap apply refuses.** Not enough `MemAvailable` (swapped data + 512 MiB). Free memory first.

**Vault won't unlock.** Needs `gocryptfs.conf` and an empty mount directory; run `wok vault doctor`.

**After docker hook, permission denied.** Log out and in for `docker` group membership.
