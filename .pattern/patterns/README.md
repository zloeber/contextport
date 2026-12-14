# Patterns

Project-specific procedures. Add one when a task is repeated or easy to get wrong. Skip generic Go advice.

## Template

```markdown
---
name: pattern-name
tags: [tag]
---

# Pattern Name

## Context
When this applies.

## Steps
1. Concrete step.

## Gotchas
- What usually goes wrong here.

## Verify
- Command and the result that means it worked.

## Debug
- Where to look when verify fails.

## Update Scaffold
- `.pattern/context/...` if a fact changed
- `.pattern/context/decisions.md` if a decision changed
- `.pattern/ROUTER.md` if routing or commands changed
- `.pattern/patterns/INDEX.md` if this pattern was added or renamed
```

## Adding a pattern

1. Create `.pattern/patterns/<kebab-name>.md` from the template.
2. Add a row to `INDEX.md`.
3. Point `ROUTER.md` at it if it is a common entry path.
