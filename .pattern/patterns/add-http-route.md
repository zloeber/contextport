---
name: add-http-route
tags: [http, server]
---

# Add an HTTP route

## Context

New HTTP behavior on the phase 0 server belongs in `internal/server.NewHandler`. Middleware is already applied to every route. Guest repository routes are a different surface; use `reuse-gh-relay` for those.

## Steps

1. Add `mux.HandleFunc` in `NewHandler` before the middleware wrappers. Do not wrap a single route unless the behavior must not apply to health checks.
2. Match `GET /` exactly. Any other path on `/` needs its own registration, or the `/` handler returns 404.
3. Set `Content-Type` in the handler. JSON handlers should `WriteHeader` before `Encode`, as `/api/v1/health` does.
4. Operator HTML goes through `web/templates` and `tmpl.ExecuteTemplate`. Publication HTML does not use `index.tmpl`.
5. Add a handler test in `internal/server/server_test.go` with `httptest.NewRecorder`. Add `tests/integration` only when the test needs a real client against `httptest.NewServer`.

## Gotchas

- Middleware order is fixed: access log, security headers, max bytes, recover, mux. A new wrapper must be ordered on purpose. Recover does not catch panics in wrappers outside it.
- `NewHandler` panics if template parsing fails. Tests call `NewHandler`, so a broken template fails the suite at startup of the test handler.
- `web/static/app.css` is embedded and unused. Linking it requires a static route that does not swallow `/`.
- `/readyz` returns `ready` even though the database is not opened. Do not treat it as a dependency check.
- Security headers, including CSP `default-src 'self'`, apply to the new route.

## Verify

```bash
go test -race ./internal/server/... ./tests/integration/...
```

Hit the new path and one unknown path. Unknown paths stay 404. `/healthz` still returns `ok`.

## Debug

- 404 on a route you added: the `/` handler ran because the path was not registered, or the test requested the wrong path.
- 500 `template render failed`: the template name passed to `ExecuteTemplate` is not `templates/*.tmpl` (the define name is the file name, `index.tmpl`).
- Empty body with 200: `Encode` or `Write` error was ignored. errcheck allows `_ =` and will not catch a logic bug.

## Update Scaffold

- `.pattern/context/architecture.md` — route table
- `.pattern/ROUTER.md` — if the route changes what phase 0 is
- `.pattern/context/decisions.md` — if the route crosses the operator/publication boundary
