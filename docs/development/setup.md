# Development Setup

## Prerequisites

- [mise](https://mise.jdx.dev/)
- Docker (optional for image build)

## Bootstrap

```bash
mise install
task setup
```

## Install a release

```bash
sh install.sh
```

This downloads the latest GitHub release binary for the current OS and CPU and checks `SHA256SUMS`. Release assets are `contextport-linux-amd64`, `contextport-linux-arm64`, `contextport-darwin-amd64`, and `contextport-darwin-arm64`.

## Run locally

```bash
task dev
```

Default URL: <http://127.0.0.1:8080>

## Configuration

Environment variables:

- `CONTEXTPORT_LISTEN_ADDR` (default: `127.0.0.1:8080`)
- `CONTEXTPORT_DATA_DIR` (default: `./data`)
- `CONTEXTPORT_DATABASE_PATH` (default: `./data/contextport.db`)
- `CONTEXTPORT_LOG_LEVEL` (`debug|info|warn|error`)
- `CONTEXTPORT_MAX_REQUEST_BYTES` (default: `1048576`)
- `GITHUB_TOKEN` (GitHub token with read access to the repositories you publish; used when `CONTEXTPORT_GITHUB_TOKEN` is unset)
- `CONTEXTPORT_GITHUB_TOKEN` (optional override of `GITHUB_TOKEN`)
- `CONTEXTPORT_OPERATOR_TOKEN` (required when the listen address is not loopback)
- `CONTEXTPORT_DEMO` (`true` serves the built-in `contextport/handbook` repository)
- `CONTEXTPORT_SCAN_CONTENT` (default: `true`)
- `CONTEXTPORT_TUNNEL` (`off`, `quick`, or `named`; default: `off`)
- `CONTEXTPORT_TUNNEL_TOKEN` (required for `named`; passed to `cloudflared` as `TUNNEL_TOKEN`)
- `CONTEXTPORT_TUNNEL_HOSTNAME` (required for `named`; a DNS name such as `tunnel.example.com`)
- `CONTEXTPORT_TUNNEL_LISTEN` (default: `127.0.0.1:8081`; loopback guest listener for `quick` and `named`)

`quick` and `named` need `cloudflared` on `PATH`. The container image does not include it. The guest listener serves `/s/` and `/static/` only. The dashboard stays on `CONTEXTPORT_LISTEN_ADDR`. While the tunnel is running, a new guest link uses the public `https` origin.

`task dev:demo` sets `CONTEXTPORT_DEMO=1`.
