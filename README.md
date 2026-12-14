# ContextPort

Publish knowledge, not infrastructure.

ContextPort is a self-hosted knowledge publishing and access gateway for private repositories. It provides:

- A browser-first operator dashboard.
- A separate external HTTP interface for published content.
- Security-first publication controls and capability-based access (planned in phased delivery).

## Current status

The operator dashboard registers a repository, scans it, and creates a revocable read-only link. Guests open `/s/{capability}/` and browse the filtered tree. Path filtering, the GitHub client, and secret scanning are adapted from [gh-relay](https://github.com/soub4i/gh-relay). See `docs/decisions/0003-reuse-gh-relay.md`.

Try it without a GitHub token:

```bash
task dev:demo
```

Then open <http://127.0.0.1:8080> and add `contextport/handbook`.

With a real repository, set `CONTEXTPORT_GITHUB_TOKEN` and leave demo mode off. A non-loopback bind, including the container image, also requires `CONTEXTPORT_OPERATOR_TOKEN`.

## Quickstart

```bash
mise install
task setup
task dev
```

Then open: <http://127.0.0.1:8080>

## Development tasks

Run a full local quality gate:

```bash
task check
```

See `docs/development/setup.md` and `docs/development/tasks.md` for details.
