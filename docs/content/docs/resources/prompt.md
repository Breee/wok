---
title: Prompt
weight: 5
---

```yaml
kind: Prompt
spec:
  type: starship
  config: starship.toml
```

Shell init exports `STARSHIP_CONFIG` as the file beside `prompt.yaml`. Edit `starship.toml` directly; wok never generates or overwrites it. Changes to the TOML affect subsequent prompts; changing the path needs a shell-init reload. Removing the setting takes effect only in a new shell, because shell init never unsets exported variables.
