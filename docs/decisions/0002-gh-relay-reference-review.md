# ADR 0002: gh-relay Reference Review and Selective Reuse

- Status: Partially superseded by ADR 0003
- Date: 2026-12-13

The findings below still apply. The decision to implement ContextPort independently, and to avoid using gh-relay source, is superseded by ADR 0003.

## Context

ContextPort should learn from `soub4i/gh-relay` while avoiding direct dependency on its internal design.

## Findings

Useful patterns to adapt:

1. Keep sharing endpoints simple and HTTP-first.
2. Keep repository access read-only for published views.
3. Use explicit filtering before content exposure.
4. Prefer straightforward Go server/runtime deployment.

Limitations to avoid inheriting blindly:

1. Do not couple ContextPort to MCP/agent-specific integrations.
2. Strengthen publication capability lifecycle (scope, expiry, revocation, auditing).
3. Keep dashboard/operator concerns separate from external publication API.
4. Preserve explicit provenance metadata in responses and snapshot artifacts.

## Decision

Implement ContextPort functionality independently, applying only validated architectural concepts from gh-relay.

## Consequences

- Better alignment with ContextPort security and portability requirements.
- Reduced risk of carrying over assumptions that do not match product goals.
