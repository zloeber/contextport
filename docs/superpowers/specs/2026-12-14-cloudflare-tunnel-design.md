# Cloudflare tunnel

- Status: Implemented.
- Date: 2026-12-14

## Problem

The server listens on loopback by default, so a guest link copied from the dashboard is invisible to ChatGPT and Claude. A Cloudflare tunnel should publish the guest surface on an HTTPS hostname. The operator dashboard stays on the local listener.

Publication sources stay as they are: GitHub, or the demo handbook. This work does not add local folders, snapshots, or ngrok.

## Requirements

- `CONTEXTPORT_TUNNEL` is `off`, `quick`, or `named`. The default is `off`.
- `quick` starts a Cloudflare quick tunnel. It needs no account. The public URL is a `*.trycloudflare.com` hostname and changes every time that tunnel starts.
- `named` starts a remotely managed tunnel. It requires `CONTEXTPORT_TUNNEL_TOKEN` and `CONTEXTPORT_TUNNEL_HOSTNAME`. The public origin is `https://` plus that hostname and stays stable across restarts.
- `quick` and `named` come up with the process. The dashboard can stop that mode and start it again without a restart. `off` has no tunnel controls.
- The public hostname serves guest pages and guest static files only. The dashboard, login, health, and operator posts stay on the main listener.
- While the tunnel is running, a newly revealed guest link uses the public `https` origin. While it is stopped, the link uses the dashboard request host.
- A missing `cloudflared`, a bad guest bind, or a tunnel that exits does not stop the main server.
- The token is not placed on the command line, not written to logs, and not included in dashboard errors.
- The distroless image is unchanged. It does not contain `cloudflared`. The tunnel runs where `cloudflared` is on `PATH`.

## Approach

Use a second loopback listener for the public surface, and spawn `cloudflared` against that listener.

`internal/tunnel` adapts the gh-relay Cloudflare quick tunnel: `cloudflared tunnel --url` and a scan of stderr for `https://*.trycloudflare.com`. Named mode runs `cloudflared tunnel run` with `TUNNEL_TOKEN` set on that process only. The MIT copyright notice stays on copied files. Ngrok is not copied. `github.com/soub4i/gh-relay` is not added to `go.mod`.

Two alternatives were set aside:

- One listener that filters by `Host` shares the dashboard port with tunnel traffic. `cloudflared` connects from loopback, so the `Host` header would be the only boundary.
- Leaving `cloudflared` entirely to the operator removes process start, stop, and the dashboard controls.

## Architecture

The main server stays on `CONTEXTPORT_LISTEN_ADDR` and keeps every route it has today.

For `quick` or `named`, the process also binds a guest listener. The default address is `127.0.0.1:8081`, from `CONTEXTPORT_TUNNEL_LISTEN`. That listener must be loopback and must differ from the main listen address. It mounts only:

- `GET /static/`
- `GET /s/{token}`
- `GET /s/{token}/`
- `GET /s/{token}/browse`
- `GET /s/{token}/api/tree`
- `GET /s/{token}/api/blob`
- `GET /s/{token}/api/commits`

Those handlers are the existing guest handlers. Capability checks, path filtering, rate limiting, and audit events stay in `publish.Service`. The listener uses the same access log, security headers, body limit, and recover middleware. Access logs redact `/s/{token}/...`.

Quick mode runs `cloudflared tunnel --url http://<guest-host>:<guest-port>` and waits up to 30 seconds for the trycloudflare URL. Named mode runs `cloudflared tunnel run`. The operator points that hostname's Cloudflare ingress at the guest listener. ContextPort does not configure the ingress.

Tunnel state lives in the process. Stop kills `cloudflared` and clears the public origin. The guest listener stays bound. Start launches `cloudflared` again. A new quick tunnel receives a new URL.

The dashboard, when the mode is `quick` or `named`, shows the mode, the public origin or the last error, and Start or Stop for that mode. `POST /tunnel/start` and `POST /tunnel/stop` use the same operator session and CSRF checks as the other dashboard posts. `off` does not register those routes and does not show the controls.

## Request path

`Load` reads the tunnel variables with `os.LookupEnv`. An empty value replaces the default. An empty `CONTEXTPORT_TUNNEL` fails `Validate`. An empty token, hostname, or guest listen address fails `Validate` only when that mode requires it.

`off` starts only the main server.

`quick` or `named` binds the guest listener, then starts `cloudflared`. If the guest listener does not bind, `cloudflared` is not started. Named mode sets the public origin to `https://` plus the hostname once `cloudflared` is running. Creating a publication still stores the token hash and puts the raw token in the reveal cookie. When the tunnel is running, the revealed link is the public origin plus `/s/` and the token. The origin has no trailing slash. When the tunnel is stopped, `publicURL` keeps today's request-host behavior.

On SIGINT or SIGTERM the process kills `cloudflared`, then shuts down the guest listener and the main server within the existing shutdown timeout.

## Failure behavior

These configuration errors exit before listen:

- `CONTEXTPORT_TUNNEL` is not `off`, `quick`, or `named`, including an empty value.
- Mode is `named` and the token or hostname is missing.
- The hostname has a scheme, path, port, userinfo, or is not a DNS name.
- Mode is `quick` or `named` and the guest listen address is empty, not loopback, or equal to the main listen address.

`off` does not validate the token, hostname, or guest listen address. `quick` ignores a token if one is present.

These runtime failures leave the main server up. The log records the error and omits the token, the command line, and `cloudflared` stderr. Stderr is discarded. The dashboard shows one fixed message:

| Condition | Dashboard message |
|-----------|-------------------|
| `cloudflared` is not on `PATH` | `cloudflared is not installed` |
| Quick mode waits 30 seconds with no trycloudflare URL | `timed out waiting for the tunnel URL` |
| The process exits before the tunnel is up, or exits after it was up | `the tunnel stopped` |
| The guest address cannot be bound | `the guest listener could not be bound` |

If `cloudflared` exits after the tunnel was up, the public origin is cleared. The process does not start it again. Stop when already stopped, and start when already running, leave the current state in place and do not spawn a second process. `POST /tunnel/start` and `POST /tunnel/stop` are 404 when the mode is `off`. CSRF and session failures match the other dashboard posts.

On the guest listener, an unknown path is 404 and a non-GET on a registered path is 405. A bad or expired capability stays a 404 with the existing rate limit.

A kill error during shutdown is logged without the token, and shutdown continues.

The operator-token rule is unchanged: a non-loopback main listen address still requires `CONTEXTPORT_OPERATOR_TOKEN`. The guest listener cannot be that public bind.

## Tests

Extend `TestLoadOverrideAndValidation` for the default `off` mode, accepted `quick` and `named` settings, and each configuration failure above.

`internal/tunnel` tests read a trycloudflare URL from a fake stderr reader, and named mode reports `https://` plus the configured hostname. Error strings must not contain a token. Do not copy ngrok tests or any gh-relay test that starts a process. No test runs `cloudflared`.

HTTP tests use a fake tunnel with `URL` and `Close`. The guest listener serves `GET /s/...` and `GET /static/`, and returns 404 for `/`, `/healthz`, and `POST /repos`. A non-GET on a guest path is 405. With mode `off`, `POST /tunnel/start` is 404. A running tunnel makes the revealed link use the public `https` origin. After stop, the next revealed link uses the dashboard request host. Start while running keeps the current origin. A failed start shows `cloudflared is not installed` and the dashboard still loads.

`task check` is the gate. It does not contact Cloudflare.

## Docs the implementation updates

- `docs/development/setup.md` and `.pattern/context/setup.md` for the four `CONTEXTPORT_TUNNEL*` variables.
- `.pattern/context/architecture.md`, `.pattern/context/stack.md` if a dependency is added, `.pattern/ROUTER.md`, and this decision's index entry once the package exists.

No dependency is added for this design. `cloudflared` stays an external binary.
