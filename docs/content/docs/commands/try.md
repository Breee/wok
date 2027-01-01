---
title: try
weight: 3
---

Enabled by `Shell.spec.tryDirectory` (see [Shell]({{< relref "/docs/resources/shell" >}})). Experiments are `YYYY-MM-DD-name` directories, created on first use with mode 0700.

```bash
try NAME                            # shell function
wok try [QUERY...]                  # prints the path only
try https://host/user/repo.git      # clone
wok try clone URL [NAME]            # -> YYYY-MM-DD-user-repo
```

`wok try` prints only the chosen path; the generated `try` shell function `cd`s into it. Removing `tryDirectory` and reloading shell init removes the function.

## Behavior

- Existing directories are fuzzy-matched, recent ones rank higher.
- **Interactive** (stdin and stdout are terminals): an inline picker (drawn on stderr, not full-screen) opens with a query input. Keys: `↑/↓` or `ctrl+p/ctrl+n` move, `enter` selects (or creates a new dated directory from the typed name), `esc`/`ctrl+c` cancel.
- **Non-interactive**: with a query and a match, the best match is printed; otherwise a new directory is created and printed.

## Logo

On the picker's start view (empty query) a logo is drawn beside the list when the terminal is large enough (enough columns for the art and at least 3 list rows remain). It disappears once you type. If `COLORTERM` is `truecolor`/`24bit` and a UTF-8 locale is set (`LC_ALL`, `LC_CTYPE` or `LANG`), the colored ANSI art is used; otherwise a plain Braille fallback.
