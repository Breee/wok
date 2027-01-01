---
title: Install
weight: 1
---

Requires Linux and, for tool reconciliation, [Uniget](https://github.com/uniget-org/cli) and `crontab`.

## Release archive

```bash
version=v0.1.0
arch=amd64  # or arm64
curl -fLO "https://github.com/Breee/wok/releases/download/${version}/wok_${version}_linux_${arch}.tar.gz"
curl -fLO "https://github.com/Breee/wok/releases/download/${version}/SHA256SUMS"
grep "wok_${version}_linux_${arch}.tar.gz" SHA256SUMS | sha256sum -c -
tar -xzf "wok_${version}_linux_${arch}.tar.gz"
sudo install -m 0755 wok /usr/local/bin/wok
```

The archive also contains example configuration under `config/`. Copy it to a writable directory before customizing.

## Go

```bash
go install github.com/Breee/wok@v0.1.0   # Go 1.26+
```

## From source

```bash
git clone https://github.com/Breee/wok && cd wok
make build
./wok --config ./config validate
```

Run wok as your normal user, never `sudo wok`.

## Selecting the configuration

`--config DIR` selects the directory. `WOK_CONFIG` is also read, and legacy `SETUP_CONFIG`. Precedence: `--config`, then `WOK_CONFIG`, then `SETUP_CONFIG`. The API group (`config.wachter.sh/v1alpha1`), `SETUP_CONFIG` and the ownership state path (`system-setup`) keep their legacy names for compatibility.
