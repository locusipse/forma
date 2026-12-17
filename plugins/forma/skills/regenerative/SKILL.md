---
name: regenerative
description: Use Forma’s regenerative shape when an implementation unit should be reproducible from a tracked chain of intent and requirements.
---

# Regenerative

Follow the shared [authoring, review and version rules](../../references/authoring.md).

Capture the source specification and its clauses in `clauses.md`. Normalize clauses into unambiguous canonical requirements in `requirements.md`, retaining their origins. In `units.md`, define each replaceable implementation unit, its inputs, interface, preserved external state and acceptance checks. Trace source → clause → requirement → unit → verification. State what must survive regeneration and how a fresh implementation is judged equivalent. Check both directions for dropped clauses or units without an origin. Deliver the regeneration contract before any code generation. This shape adapts the Phoenix Architecture method.

Start from [clauses.md](templates/clauses.md), [requirements.md](templates/requirements.md), [units.md](templates/units.md). Keep each template’s headings as written: the content under them adapts to the feature, and a heading may be added below them, but none is renamed or removed. The title may name the feature. Preserve the stages and traceability.
