# Components

## Application lifecycle (`internal/app`)

- Builds HTTP server from config.
- Starts serving.
- Handles cancellation and bounded graceful shutdown.

## Configuration (`internal/config`)

- Uses deterministic environment-based configuration.
- Provides defaults and validation.

## HTTP server (`internal/server`)

- Handles health/readiness endpoints.
- Exposes versioned management health endpoint (`/api/v1/health`).
- Renders initial dashboard shell for browser operators.
- Applies baseline security headers and request-body limits.

## Web assets (`web`)

- Embedded templates for server-side rendering.
- Keeps dashboard shell independent from future publication APIs.
