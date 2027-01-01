---
title: Commands
weight: 2
---

Global flag: `--config DIR`.

| Command | Purpose |
|---|---|
| [`validate`]({{< relref "validate-plan-apply" >}}) | Validate configuration |
| [`plan`]({{< relref "validate-plan-apply" >}}) | Show pending changes |
| [`apply`]({{< relref "validate-plan-apply" >}}) | Reconcile tools, APT packages, cron and swap |
| `status` | Show configuration summary and vault state |
| [`shell init bash`]({{< relref "shell-init" >}}) | Print Bash initialization |
| [`try`]({{< relref "try" >}}) | Experiment directories |
| [`add tool\|package`]({{< relref "add-edit" >}}) | Search and add declarations |
| [`edit FILE`]({{< relref "add-edit" >}}) | Edit, validate, save |
| [`try clone URL [NAME]`]({{< relref "try" >}}) | Clone into a dated experiment directory |
| [`vault ...`]({{< relref "/docs/resources/vault" >}}) | Vault lifecycle and secrets |
| [`vault passage`]({{< relref "/docs/resources/vault" >}}) | Run Passage against the mounted store |
| [`vault list`]({{< relref "/docs/resources/vault" >}}) | List secret names |
| [`vault yubikey`]({{< relref "/docs/resources/vault" >}}) | Register YubiKey identities |
