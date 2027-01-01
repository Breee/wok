---
title: Kubernetes
weight: 6
---

Configures Kubernetes shell integration via shell init.

- `KUBECONFIG` is built from regular files in `spec.kubeconfigDirectory` (configurable), excluding hidden files and `.aes` files, in filename order (this decides which duplicate contexts win). Paths containing `:` are skipped with a warning. A missing or empty directory leaves `KUBECONFIG` unchanged. No kubeconfig is modified or fetched.
- `kuberc` is resolved relative to the YAML; `KUBE_EDITOR` is set declaratively.
- `KUBERC` and `KUBECTL_KUBERC=true` are exported when the kuberc file exists.
- With `spec.completion: true`, interactive Bash loads kubectl completion (for `k`); `ks` completion is added only when the alias `ks` is `kubeswitch` and `kubeswitch` is installed.
- The bundled `kuberc` adds `getn` and all-namespace `brokenpods`, `pendingpods`, `failedpods`. `brokenpods` uses the selector `status.phase!=Running,status.phase!=Succeeded` and cannot catch every container error in a Running pod.

## Sofka

`spec.sofkaConfig: sofka/config.toml` exports `SOFKA_CONFIG_DIR` (resolved relative to `kubernetes.yaml`). The bundled config offers a troubleshooting workspace (`Ctrl-W`, Tab), bookmarks (CrashLoopBackOff, image errors, failed/pending pods) opened from the `:` palette or `sofka --bookmark "CrashLoopBackOff"`, and an image layout via `:pods -o images`. Views do not change context or enable writes.
