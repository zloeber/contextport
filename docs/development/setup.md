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
