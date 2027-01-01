---
title: shell init
weight: 2
---

Add to `~/.bashrc`, using absolute paths:

```bash
eval "$(/absolute/path/to/wok --config /absolute/path/to/config shell init bash)"
```

Shell, Prompt, Kubernetes, Aliases and Vault settings are read when this line runs, not by `apply`. Re-evaluate it in an existing shell to update or remove aliases from a previous initialization. The output is generated entirely from the declared resources; it does not source legacy startup helpers or modify kubeconfig files and does not export secrets.

Removing a setting that exports a variable (for example `STARSHIP_CONFIG`) takes effect only in a new shell: init never unsets exported variables.

Do not load a legacy shell configuration alongside it unless overlapping aliases and prompt are intended.
