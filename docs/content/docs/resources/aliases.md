---
title: Aliases
weight: 4
---

`Aliases` maps alias names to command strings; several resources are merged.

```yaml
kind: Aliases
metadata:
  name: git
spec:
  gc: git commit -m
  gs: git status
```

Aliases are loaded by shell init; re-evaluating it updates or removes aliases from a previous initialization. The bundled config defines `gc gs ga gp gg gd k kevents ks p ll lt` (`ll` and `lt` use `eza`).
