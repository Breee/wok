---
title: New machine setup
weight: 1
---

1. [Install]({{< relref "/docs/install" >}}) wok and Uniget.
2. Get your config repo (or copy the example `config/`) and `wok --config DIR validate`.
3. `sudo -v`, then `wok --config DIR plan` and review.
4. `wok --config DIR apply`.
5. Add the `eval "$(wok ... shell init bash)"` line to `~/.bashrc` and open a new terminal.
6. Optional: `wok vault init` or unlock, then `wok vault doctor`.
7. Optional krew bootstrap (see [Tools]({{< relref "/docs/resources/tools" >}})).
