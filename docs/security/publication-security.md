# Publication Security Model (Planned)

ContextPort publication security will separate concerns:

1. **Repository credentials**: only used for source retrieval.
2. **Dashboard/operator auth**: controls publication management actions.
3. **Publication capabilities**: scoped read-only external access tokens.

## Capability requirements

- Cryptographically secure random secrets.
- Expiration + immediate revocation.
- Stored hashed secret representation.
- Scope bound to one publication.
- Audit logging for access.

## Non-goals

- Exposing repository credentials to consumers.
- Relying on MCP, browser extensions, or client-side JS execution.
