# WOK - Workstation Orchestration Kit

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="img/Neon%20WOK%20Cyberpunk%20CLI%20Logo-1.png">
    <source media="(prefers-color-scheme: light)" srcset="img/Neon%20WOK%20logo%20for%20GitHub%20light%20mode-2.png">
    <img alt="WOK logo" src="img/Neon%20WOK%20Cyberpunk%20CLI%20Logo-1.png">
  </picture>
</p>

A cyberpunk kitchen for declarative workstation setup and selected
hardware-protected secrets. The Go CLI reconciles tools, APT packages, cron,
swap and shell integration from YAML resources in `config/`, plus an optional
gocryptfs/Passage vault.

**Documentation: <https://breee.github.io/wok-docs/>** ·
[Releases](https://github.com/Breee/wok/releases)

## Install

Linux; tool reconciliation needs Uniget and `crontab`.

```bash
go install github.com/Breee/wok@v0.2.0   # Go 1.26+
```

Or download a release archive (with `SHA256SUMS`) from the
[releases page](https://github.com/Breee/wok/releases), or `make build`.
Run wok as your normal user, never `sudo wok`.

## Quick start

```bash
wok --config ./config validate
sudo -v
wok --config ./config plan
wok --config ./config apply
eval "$(wok --config ./config shell init bash)"   # add to ~/.bashrc
```

See the [documentation](https://breee.github.io/wok-docs/) for resources,
commands, `wok try`, swap, the vault and guides.

## Development

See [development, releases, and security](DEVELOPMENT.md).
