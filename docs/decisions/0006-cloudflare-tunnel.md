# ADR 0006: Cloudflare tunnel

- Status: Accepted
- Date: 2026-12-14

## Context

A loopback ContextPort server is invisible to ChatGPT and Claude. gh-relay already starts an optional Cloudflare quick tunnel by running `cloudflared`. ContextPort publications last past a single process, and the operator dashboard must not be exposed on the public hostname.

Local folder sources are a separate effort. This decision does not include them.

## Decision

Add an optional Cloudflare tunnel as specified in `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md`.

- `CONTEXTPORT_TUNNEL` selects `off` (the default), `quick`, or `named`.
- `quick` and `named` start with the process. The dashboard can stop and start that same mode.
- A second loopback listener serves `GET /s/` and `GET /static/` only. `cloudflared` forwards to that listener.
- `quick` adapts the gh-relay quick tunnel and reads a `*.trycloudflare.com` URL. `named` runs `cloudflared tunnel run` with `TUNNEL_TOKEN` on that process and uses `CONTEXTPORT_TUNNEL_HOSTNAME`.
- Revealed guest links use the public `https` origin while the tunnel is running.
- A tunnel failure stays on the dashboard. The main server keeps running.
- Ngrok is not copied. The distroless image is not changed. The token is never logged.

## Consequences

- Operators who want a public guest URL install `cloudflared` on the host. The container image still has no tunnel.
- A quick-tunnel URL changes on every start. A named hostname stays stable, and the operator sets its Cloudflare ingress to the guest listener.
- Implementation follows the spec's tests and does not require a live Cloudflare account in CI.
