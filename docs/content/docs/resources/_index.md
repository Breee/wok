---
title: Resources
weight: 3
---

Each file in `config/` holds a resource of the form:

```yaml
apiVersion: config.wachter.sh/v1alpha1
kind: Tools
metadata:
  name: workstation
spec: {}
```

Kinds: `Tools`, `APTPackages`, `Shell`, `Prompt`, `Kubernetes`, `Aliases`, `Swap`, `Vault`. Unlike the other kinds, multiple `Aliases` resources are merged. Application-specific configuration is not managed.

Typical layout:

```text
config/
  tools.yaml  packages.yaml  shell.yaml  prompt.yaml  starship.toml
  kubernetes.yaml  kuberc  sofka/config.toml
  swap.yaml  vault.yaml
  aliases/git.yaml  aliases/shell.yaml
```
