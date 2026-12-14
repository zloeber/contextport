---
name: add-config-setting
tags: [config]
---

# Add a config setting

## Context

Runtime settings live on `config.Config` and are loaded only from the environment in `config.Load`. There is no config file.

## Steps

1. Put the default on the right nested struct in `Default`: `Server`, `Storage`, or `Log`.
2. Override it in `Load` with `getEnv("CONTEXTPORT_...")`. Parse numbers and durations before `Validate`.
3. Reject empty or non-positive values in `Validate` when a zero value would break the server.
4. Extend `TestLoadOverrideAndValidation` with `t.Setenv`, and add a failure test if invalid input must error.
5. Document the variable in `docs/development/setup.md` and `.pattern/context/setup.md`.

## Gotchas

- `getEnv` uses `os.LookupEnv`. Setting the variable to empty overrides the default and should fail validation, not silently fall back.
- Timeouts are not env-configurable today. A new timeout needs a field, a default, and validation. Do not special-case it in `app.Run`.
- `StorageConfig` is loaded and validated and never read by `app` or `server`. A new storage setting is unused until some other package opens it.
- Log levels are the four names in `parseLogLevel`. `warning` is not accepted; the word is `warn`.
- Do not add `GH_RELAY_*` names. Map adapted gh-relay knobs onto `CONTEXTPORT_*`.

## Verify

```bash
go test -race ./internal/config/...
```

`TestLoadDefaults` still expects `127.0.0.1:8080` when the variables are unset. Run it in a shell that does not export `CONTEXTPORT_*`.

## Debug

- Default test fails locally: the shell exported `CONTEXTPORT_LISTEN_ADDR` or another `CONTEXTPORT_*` variable. `Load` sees the process environment.
- Process exits before listen: `main` logs `failed to load configuration` and exits 1. The message is the `Validate` or parse error.

## Update Scaffold

- `.pattern/context/setup.md` — the env table
- `.pattern/context/architecture.md` — if the setting changes startup or shutdown behavior
- `.pattern/ROUTER.md` — only if operators need a new command or default URL
