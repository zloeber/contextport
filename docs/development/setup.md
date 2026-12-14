# Development Setup

## Prerequisites

- [mise](https://mise.jdx.dev/)
- Docker (optional for image build)

## Bootstrap

```bash
mise install
task setup
```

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
- `CONTEXTPORT_GITHUB_TOKEN` (GitHub token with read access to the repositories you publish)
- `CONTEXTPORT_OPERATOR_TOKEN` (required when the listen address is not loopback)
- `CONTEXTPORT_DEMO` (`true` serves the built-in `contextport/handbook` repository)
- `CONTEXTPORT_SCAN_CONTENT` (default: `true`)

`task dev:demo` sets `CONTEXTPORT_DEMO=1`.
