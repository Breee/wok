---
title: add and edit
weight: 4
---

## add

```bash
wok add tool [NAME]
wok add package [NAME]
```

`add tool` searches Uniget (`uniget search`, requires `uniget` on `PATH`) and lets you select a match. `add package` performs no search; the name is used as typed.

Both then offer optional `beforeInstall` and `afterInstall` hook prompts (`[y/N]`; a hook is a Bash script ended by a line containing only `.`), validate the result, and ask a final `[y/N]` confirmation. The entry is written only to `tools.yaml` (tool) or `packages.yaml` (package) in the config directory; the command fails if that file is missing.

## edit

```bash
wok --config /path/to/config edit /path/to/config/tools.yaml
```

The path is resolved against the current directory, not the config directory, and must lie inside the configuration directory; use a full path (or run from the right directory). The editor is `$VISUAL`, then `$EDITOR`, then `vi`.

Edits a YAML resource in a temporary copy of the configuration, validates it, and saves only on explicit confirmation. It never applies the change; run `plan` and `apply` afterward.
