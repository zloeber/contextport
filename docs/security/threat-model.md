# Threat Model (Initial)

## Assets

- Repository credentials (future integration).
- Publication capabilities (future phase).
- Snapshot artifacts and metadata.
- Operator session and dashboard actions.

## Primary threats

1. Unauthorized publication access.
2. Secret leakage through source files or logs.
3. Path traversal and arbitrary file reads.
4. Excessive request payload abuse.
5. Cross-site request forgery for management mutations.

## Initial mitigations implemented now

- Security headers on all HTTP responses.
- Request body size limiting.
- Structured server logs. Capability URLs are redacted to `/s/:token/...`.
- Localhost default bind address. Non-loopback binds require `CONTEXTPORT_OPERATOR_TOKEN`.
- Operator session cookie and CSRF token on management forms.
- Capabilities stored as SHA-256 hashes, with expiry and revocation.
- Server-side allow/deny filtering before tree listings and file reads.
- Secret scanning blocks publication when a visible path is high risk.

## Pending mitigations (next phases)

- Dashboard authentication + CSRF protections for mutations.
- Capability generation, hashing, expiration, and revocation.
- Policy-enforced filtering across all publication endpoints.
- Access logging + rate limiting on publication URLs.
