---
title: APT packages
weight: 2
---

`APTPackages` declares names in `spec.packages` (hooks supported).

```yaml
kind: APTPackages
spec:
  packages: [nano, tree, vim]
```

`plan` reports installed packages to adopt, missing ones to install and managed ones dropped from the declaration. Installation needs `sudo -v`. wok uses existing package indexes and never runs `apt-get update`, upgrades packages or removes them: deleting a name only forgets ownership. Uninstall manually with `apt`.
