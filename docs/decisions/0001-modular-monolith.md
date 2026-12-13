# ADR 0001: Modular Monolith Baseline

- Status: Accepted
- Date: 2026-12-13

## Context

ContextPort needs secure publication behavior quickly, while preserving long-term extensibility and low operational overhead.

## Decision

Start with a single Go binary, SQLite metadata storage, and filesystem artifacts. Maintain package-level boundaries for future decomposition.

## Consequences

- Faster delivery for secure publishing vertical slices.
- Fewer deployment dependencies.
- Clear seams for repository adapters, policy engine, and publication gateway in future phases.
