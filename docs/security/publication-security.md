# Publication Security Model (Planned)

ContextPort publication security will separate concerns:

1. **Working tree**: the process reads a local Git directory. There is no GitHub token. The remote agent does not receive Git credentials or a Git write command.
2. **Dashboard/operator auth**: controls publication management actions, including approval of a `propose` change set.
3. **Publication capabilities**: scoped external tokens. The default is `read`. `apply` can write a validated change set without that approval.

## Capability requirements

- Cryptographically secure random secrets.
- Expiration + immediate revocation.
- Stored hashed secret representation.
- Scope bound to one workspace. A capability for another workspace cannot read or apply this workspace's change set.
- Audit logging for access.

## Non-goals

- Exposing repository credentials to consumers.
- Relying on MCP, browser extensions, or client-side JS execution.
