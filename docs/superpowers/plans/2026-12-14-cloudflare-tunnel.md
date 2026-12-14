# Cloudflare Tunnel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Publish guest routes on an optional Cloudflare tunnel without exposing the operator dashboard.

**Architecture:** `CONTEXTPORT_TUNNEL` selects `off`, `quick`, or `named`. A second loopback listener serves only `GET /s/` and `GET /static/`. `cloudflared` is spawned against that listener. The dashboard can stop and start the configured mode. Revealed links use the public `https` origin while the tunnel is running.

**Tech Stack:** Go 1.26, stdlib `net/http` and `os/exec`, existing SQLite server, no new module dependencies.

## Global Constraints

- `CONTEXTPORT_TUNNEL` is `off`, `quick`, or `named`. The default is `off`.
- `quick` needs no account. Its public URL matches `https://[a-z0-9-]+.trycloudflare.com` and changes every start.
- `named` requires `CONTEXTPORT_TUNNEL_TOKEN` and `CONTEXTPORT_TUNNEL_HOSTNAME`. The origin is `https://` plus that hostname.
- `quick` and `named` start with the process. The dashboard can stop and start that same mode. `off` registers no tunnel routes.
- The guest listener default is `127.0.0.1:8081` (`CONTEXTPORT_TUNNEL_LISTEN`). It must be loopback and must differ from the main listen address.
- Guest listener routes are only `GET /static/`, `GET /s/{token}`, `GET /s/{token}/`, `GET /s/{token}/api/tree`, `GET /s/{token}/api/blob`, and `GET /s/{token}/api/commits`.
- A missing `cloudflared`, a bind failure, or a tunnel exit leaves the main server up.
- Dashboard messages are exactly `cloudflared is not installed`, `timed out waiting for the tunnel URL`, `the tunnel stopped`, and `the guest listener could not be bound`.
- The token is passed as `TUNNEL_TOKEN` on the `cloudflared` process only. It is not an argument, not logged, and not part of an error string. Stderr is discarded.
- Quick mode waits 30 seconds for the URL. Named mode sets the origin once the process is running. The process does not auto-restart.
- Start while running and stop while stopped do not spawn a second process.
- Ngrok is not copied. `github.com/soub4i/gh-relay` is not added to `go.mod`. Copied files keep the MIT copyright notice.
- The distroless image is not changed. Publication sources stay GitHub or the demo handbook.
- No test runs `cloudflared`. `task check` does not contact Cloudflare.
- JSON `log/slog` only. Access logs redact `/s/{token}/...`.

---

### Task 1: Tunnel configuration

**Files:**
- Modify: `internal/config/config.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Consumes: existing `Load`, `Validate`, `getEnv`, `loopbackAddr`
- Produces: `config.TunnelOff`, `config.TunnelQuick`, `config.TunnelNamed`, `Config.Tunnel` with `Mode`, `Token`, `Hostname`, `ListenAddr`

- [ ] **Step 1: Write the failing test**

Add to `internal/config/config_test.go`:

```go
func TestTunnelDefaultsOff(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel.Mode != TunnelOff || cfg.Tunnel.ListenAddr != "127.0.0.1:8081" {
		t.Fatalf("tunnel = %#v", cfg.Tunnel)
	}
}

func TestTunnelQuickRequiresDistinctLoopback(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "quick")
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "127.0.0.1:8080")
	if _, err := Load(); err == nil {
		t.Fatal("expected guest listen to differ from the main listen address")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "0.0.0.0:8081")
	if _, err := Load(); err == nil {
		t.Fatal("expected loopback guest listen")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "127.0.0.1:8081")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel.Mode != TunnelQuick {
		t.Fatalf("mode = %s", cfg.Tunnel.Mode)
	}
}

func TestTunnelNamedRequiresTokenAndHostname(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "named")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing token and hostname to fail")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_TOKEN", "secret-token")
	t.Setenv("CONTEXTPORT_TUNNEL_HOSTNAME", "https://tunnel.example.com/path")
	if _, err := Load(); err == nil {
		t.Fatal("expected hostname with a scheme and path to fail")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_HOSTNAME", "tunnel.example.com")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel.Hostname != "tunnel.example.com" || cfg.Tunnel.Token != "secret-token" {
		t.Fatalf("tunnel = %#v", cfg.Tunnel)
	}
}

func TestTunnelModeRejectsEmpty(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected empty tunnel mode to fail")
	}
}

func TestTunnelOffIgnoresUnusedSettings(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "off")
	t.Setenv("CONTEXTPORT_TUNNEL_HOSTNAME", "https://nope")
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "0.0.0.0:1")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/config/ -count=1`
Expected: FAIL because `Config.Tunnel` and `TunnelOff` are undefined.

- [ ] **Step 3: Write minimal implementation**

Add the tunnel types, env loading, and validation in `internal/config/config.go`. `off` does not validate token, hostname, or guest listen. `quick` ignores a token. A hostname must be a DNS name with at least two labels and no scheme, path, port, userinfo, or IP address.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/config/ -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "$(cat <<'EOF'
feat: validate optional Cloudflare tunnel settings

EOF
)"
```

### Task 2: cloudflared launcher and controller

**Files:**
- Create: `internal/tunnel/tunnel.go`
- Create: `internal/tunnel/tunnel_test.go`
- Create: `internal/tunnel/controller.go`
- Create: `internal/tunnel/controller_test.go`

**Interfaces:**
- Consumes: `config.TunnelConfig`
- Produces:
  - `tunnel.ErrNotInstalled`, `tunnel.ErrTimedOut`, `tunnel.ErrStopped`, `tunnel.ErrGuestBind` as those exact strings
  - `type Tunnel interface { URL() string; Close() error; Done() <-chan struct{} }`
  - `func ReadCloudflareURL(r io.Reader, timeout time.Duration) (string, error)`
  - `func NamedOrigin(hostname string) string`
  - `var LookPath = exec.LookPath`
  - `func Open(ctx context.Context, cfg config.TunnelConfig, guestURL string) (Tunnel, error)`
  - `type Controller struct` with `NewController(cfg config.TunnelConfig, guestURL string, open func(context.Context, config.TunnelConfig, string) (Tunnel, error)) *Controller`
  - `func (c *Controller) Start(ctx context.Context) Status`
  - `func (c *Controller) Stop() Status`
  - `func (c *Controller) Fail(message string)`
  - `func (c *Controller) Status() Status`
  - `type Status struct { Mode string; Origin string; Err string; Running bool }`

- [ ] **Step 1: Write the failing tests**

`ReadCloudflareURL` returns `https://abc-def.trycloudflare.com` from a reader that contains that URL and returns `ErrTimedOut` when the reader never yields one. `NamedOrigin("tunnel.example.com")` returns `https://tunnel.example.com`. With `LookPath` stubbed to fail, `Open` for quick mode returns `ErrNotInstalled` and the error text does not contain the token. Controller `Start` with an opener that returns a fake tunnel sets `Running` and `Origin`. A second `Start` does not call the opener again. `Stop` clears the origin. `Start` after the fake `Done` channel fires leaves `Err == ErrStopped`. `Fail(ErrGuestBind)` sets that error and `Running == false`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/tunnel/ -count=1`
Expected: FAIL because the package does not exist.

- [ ] **Step 3: Write minimal implementation**

Quick mode runs `cloudflared tunnel --url <guestURL>`, scans stderr for the trycloudflare URL for 30 seconds, then discards the rest of stderr. Named mode runs `cloudflared tunnel run` with `TUNNEL_TOKEN` appended to that process environment and uses `NamedOrigin`. `Close` kills the process. The controller watches `Done` and sets `ErrStopped` unless `Stop` already ran. Copyright header on `tunnel.go`: the gh-relay MIT notice plus the adaptation line used by `internal/github/client.go`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/tunnel/ -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/tunnel
git commit -m "$(cat <<'EOF'
feat: start and stop a cloudflared process for guest traffic

EOF
)"
```

### Task 3: Guest listener, dashboard controls, and revealed links

**Files:**
- Modify: `internal/server/server.go`
- Modify: `internal/server/operator.go`
- Modify: `internal/server/auth.go`
- Modify: `web/templates/dashboard.tmpl`
- Test: `internal/server/tunnel_test.go`

**Interfaces:**
- Consumes: `tunnel.Controller`, `tunnel.Status`, existing guest handlers and `publicURL`
- Produces: `NewGuestHandler(cfg, logger, version, deps) http.Handler`. `Dependencies.Tunnel *tunnel.Controller`. Routes `POST /tunnel/start` and `POST /tunnel/stop` only when mode is not `off`.

- [ ] **Step 1: Write the failing test**

`internal/server/tunnel_test.go` covers:

- Guest handler: `GET /static/favicon.svg` is 200, `GET /` and `GET /healthz` and `POST /repos` are 404, `POST /s/token/` is 405.
- Mode `off`: `POST /tunnel/start` is 404, and the dashboard HTML does not contain `Tunnel`.
- Mode `quick` with a controller whose opener returns `https://abc.trycloudflare.com`: the dashboard contains that origin and a stop form. Publishing the demo handbook reveals a link that starts with `https://abc.trycloudflare.com/s/`. After `POST /tunnel/stop`, the next publication link uses the httptest host. A second start while running keeps the same origin. An opener that returns `errors.New(tunnel.ErrNotInstalled)` makes the dashboard contain `cloudflared is not installed`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/server/ -count=1 -run 'TestGuest|TestTunnel'`
Expected: FAIL because `NewGuestHandler` and the tunnel routes do not exist.

- [ ] **Step 3: Write minimal implementation**

Register the guest routes on a separate mux with the same middleware. Add tunnel fields to `dashboardPage` and a rail section with Start or Stop. `publicURL` prefers `Controller.Status().Origin` when it is non-empty. Start and stop handlers call the controller and redirect with the existing flash helper.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/server/ -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/server web/templates/dashboard.tmpl
git commit -m "$(cat <<'EOF'
feat: serve guest routes on the tunnel and copy the public link

EOF
)"
```

### Task 4: Process lifecycle

**Files:**
- Modify: `internal/app/app.go`
- Test: `internal/app/app_test.go`

**Interfaces:**
- Consumes: `tunnel.NewController`, `tunnel.Open`, `server.NewGuestHandler`, `server.NewHandler`
- Produces: `App.Run` starts the guest listener only for `quick` and `named`, calls `Fail` with `tunnel.ErrGuestBind` when listen fails, calls `Start` after a successful listen, and on shutdown calls `Stop` before shutting down both servers.

- [ ] **Step 1: Write the failing test**

Hold `127.0.0.1:0`. Build an app in quick mode whose guest address is that held port and whose main address is another free port. Run it until `/` responds. The body contains `the guest listener could not be bound`. Cancel the context and require `Run` to return.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/app/ -count=1`
Expected: FAIL because guest listen is ignored.

- [ ] **Step 3: Write minimal implementation**

Wire the controller into `New`. In `Run`, listen on the guest address before starting `cloudflared`. Shutdown order is controller `Stop`, guest `Shutdown`, main `Shutdown`, all using the existing shutdown timeout.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/app/ ./internal/server/ ./internal/tunnel/ ./internal/config/ -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/app
git commit -m "$(cat <<'EOF'
feat: start the guest listener and cloudflared with the process

EOF
)"
```

### Task 5: Operator docs and scaffold

**Files:**
- Modify: `docs/development/setup.md`
- Modify: `.pattern/context/setup.md`
- Modify: `.pattern/context/architecture.md`
- Modify: `.pattern/ROUTER.md`
- Modify: `docs/architecture/overview.md`

**Interfaces:**
- Consumes: the settings and behavior from Tasks 1–4
- Produces: env documentation and a current-state note that the tunnel is implemented

- [ ] **Step 1: Document the four variables and the guest listener**

Add `CONTEXTPORT_TUNNEL`, `CONTEXTPORT_TUNNEL_TOKEN`, `CONTEXTPORT_TUNNEL_HOSTNAME`, and `CONTEXTPORT_TUNNEL_LISTEN` to both setup docs. State that `cloudflared` must be on `PATH`, the image does not include it, and the public listener is guest-only.

- [ ] **Step 2: Update the scaffold**

In the router and architecture notes, record that quick and named tunnels are implemented and ngrok is still absent. Keep the quality gate as `task check`.

- [ ] **Step 3: Run the quality gate**

Run: `task check`
Expected: PASS

- [ ] **Step 4: Commit**

```bash
git add docs/development/setup.md docs/architecture/overview.md .pattern/context/setup.md .pattern/context/architecture.md .pattern/ROUTER.md docs/superpowers
git commit -m "$(cat <<'EOF'
docs: describe the Cloudflare tunnel settings

EOF
)"
```
