---
title: Tools
weight: 1
---

`Tools` declares Uniget tools in `spec.items`.

```yaml
spec:
  scope: system        # or user
  cron:
    enabled: true
    upgrade: "30 0 * * *"
  items: [age, bat, docker]
```

`scope: system` matches `sudo uniget list --installed -o json`; wok reads `installed_version`. `scope: user` uses user installations and your user crontab.

The managed upgrade cron block is isolated from other crontab entries. Uniget upgrades **all** installed tools in that scope, including ones wok does not manage. The optional `selfUpgrade` schedule should only be set when the Uniget executable is writable by the cron user. Removing or disabling cron removes the block on apply. See [install hooks]({{< relref "/docs/commands/validate-plan-apply" >}}).

## Docker hook (bundled example)

The bundled `docker` hook installs `nftables` (running one `apt-get update`), creates the `docker` group, links Uniget's unit files with `ln -sfn`, enables `docker.socket` and adds the sudo user to `docker` (log out and in). Never `systemctl disable docker.service` with these symlinks. The bundled `uidmap` hook sets the setuid bit on `newuidmap`/`newgidmap`.

## Krew

The bundled tools include `krew`. Bootstrap once:

```bash
krew install krew
export PATH="${KREW_ROOT:-$HOME/.krew}/bin:$PATH"
kubectl krew install virt
```

Plugins live under `~/.krew`, outside wok's inventory; removing `krew` from `Tools` does not remove them.
