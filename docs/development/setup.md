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
- `CONTEXTPORT_DATABASE_PATH` (default: `./data/contextport.db`; when unset, `contextport.db` inside `CONTEXTPORT_DATA_DIR`)
- `CONTEXTPORT_LOG_LEVEL` (`debug|info|warn|error`)
- `CONTEXTPORT_WORKSPACE` (local Git working tree; empty leaves registration to the dashboard)
- `CONTEXTPORT_MAX_REQUEST_BYTES` (default: `4194304`, 4 MiB)
- `CONTEXTPORT_MAX_FILE_BYTES` (default: `1048576`)
- `CONTEXTPORT_OPERATOR_TOKEN` (required when the listen address is not loopback)
- `CONTEXTPORT_DEMO` (`true` creates a temporary Git working tree with the handbook and registers it)
- `CONTEXTPORT_HONOR_GITIGNORE` (default: `true`)
- `CONTEXTPORT_ALLOW_VCS_METADATA_WRITES` (default: off; `1` allows create and replace of `.gitignore` and `.gitattributes`. Mandatory deny still wins)
- `CONTEXTPORT_SCAN_CONTENT` (default: `true`)
- `CONTEXTPORT_TUNNEL` (`off`, `quick`, or `named`; default: `off`)
- `CONTEXTPORT_TUNNEL_TOKEN` (required for `named`; passed to `cloudflared` as `TUNNEL_TOKEN`)
- `CONTEXTPORT_TUNNEL_HOSTNAME` (required for `named`; a DNS name such as `tunnel.example.com`)
- `CONTEXTPORT_TUNNEL_LISTEN` (default: `127.0.0.1:8081`; loopback guest listener for `quick` and `named`)

`quick` and `named` need `cloudflared` on `PATH`. The container image does not include it. The guest listener serves `/s/`, `/static/`, and bearer `/api/v1`. It does not serve the dashboard, login, health, registration, or approval. There is no GitHub token setting. The dashboard stays on `CONTEXTPORT_LISTEN_ADDR`. While the tunnel is running, a new guest link uses the public `https` origin.

`task dev:demo` sets `CONTEXTPORT_DEMO=1`.
