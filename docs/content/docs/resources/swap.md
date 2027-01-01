---
title: Swap
weight: 7
---

```yaml
kind: Swap
metadata:
  name: swap
spec:
  enabled: false
  fstab: true
  swapFiles:
    - /swap.img
```

`enabled` must be set explicitly; `swapFiles` is required when it is `false`.

## Disable (`enabled: false`)

`apply` runs `swapoff` for each path in `swapFiles` and, unless `fstab: false`, comments the exactly matching swap lines in `/etc/fstab` with the prefix `# wok: disabled `.

## Re-enable (`enabled: true`)

wok removes the prefix and runs `swapon`. A swap file not in fstab is only reported; nothing is added.

## Safety

- **Memory check:** refuses if the swapped-out data plus a 512 MiB margin does not fit in `MemAvailable`.
- **Privilege:** steps run through `sudo -n`; run `sudo -v` first. `plan` warns when swap changes need root.
- **fstab:** the first edit copies `/etc/fstab` to `/etc/fstab.wok.bak`; later edits are atomic and keep mode and owner.
- wok never runs `mkswap`, deletes swap files or changes swappiness.
