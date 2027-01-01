---
title: Shell
weight: 3
---

```yaml
kind: Shell
spec:
  fzf: true
  zoxide: true
  tryDirectory: ~/.local/share/wok/tries
  reposDirectory: ~/repos
```

Applied via [`shell init bash`]({{< relref "/docs/commands/shell-init" >}}).

- `tryDirectory` enables [`try`]({{< relref "/docs/commands/try" >}}).
- `reposDirectory` enables `cdr`: `cdr https://github.com/owner/project` or `cdr git@github.com:owner/project` enters `<reposDirectory>/github.com/owner/project`, cloning with the original URL if missing; existing directories are entered without Git; a failed clone leaves the current directory unchanged.
- `fzf` and `zoxide` are boolean toggles for those integrations.

Removing a setting and reloading shell init removes the function.
