---
title: Writing a config repo
weight: 2
---

Keep the configuration directory in its own Git repository.

- One resource per file, named by kind (`tools.yaml`, `swap.yaml`...); `Aliases` may be split by topic under `aliases/`.
- Always `apiVersion: config.wachter.sh/v1alpha1`.
- Use `wok add` / `wok edit` for guarded changes, then `validate` and `plan`.
- Commit only declarations: never identities, passwords or decrypted secrets.
- Ownership state is keyed by the absolute config path; back it up or move it with the repo.
- Point wok at it with `--config` or `WOK_CONFIG`.
