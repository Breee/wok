---
title: validate, plan, apply
weight: 1
---

```bash
wok --config ./config validate
sudo -v
wok --config ./config plan
wok --config ./config apply
wok --config ./config status
```

- `validate` loads and checks every resource; prints `Configuration is valid`.
- `plan` lists tool, APT package, cron and swap changes. It notes when root is needed (`run sudo -v before wok apply`) and that shell resources take effect only when shell integration is reloaded.
- `apply` performs the changes. Review `plan` first.
- `status` prints the config path, tools scope, whether Shell/APT packages are configured, the alias count and the vault state.

## Privileges

Operations with `scope: system` (Uniget inventory, installs/removals, root crontab) use `sudo -n`, so authenticate first with `sudo -v`; tools with `scope: user` run without sudo. APT and swap are privileged too. A failed authentication is an error, never an empty inventory.

## Ownership

`apply` adopts already-installed declared tools. Removing an adopted or installed tool from the config uninstalls it on the next apply; tools never declared are not touched. Ownership state lives under `$XDG_STATE_HOME/system-setup` (or `~/.local/state/system-setup`) and is specific to the absolute configuration directory: back it up with the config, and if you move the config, move the state file to the new path's ID.

## Install hooks

`Tools` and `APTPackages` support per-name `spec.hooks` with ordered Bash command lists `beforeInstall` and `afterInstall`. Hooks run only when wok installs a missing declared item: before-commands, installer, after-commands. Adoption and upgrades do not run hooks. A failed command stops apply without rollback; if after-install hooks failed, the next apply retries only those. Keep hooks idempotent and review them like any privileged script.

```yaml
spec:
  scope: system
  items: [uidmap]
  hooks:
    uidmap:
      afterInstall:
        - chmod u+s /usr/local/bin/newuidmap /usr/local/bin/newgidmap
```
