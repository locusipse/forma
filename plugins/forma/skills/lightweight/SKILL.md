---
name: lightweight
description: Use a short Forma spec for a small, bounded change that needs one Markdown document and observable acceptance checks.
---

# Lightweight

Follow the shared [authoring, review and version rules](../../references/authoring.md).

Write one `spec.md`. Open with the user-visible change and its boundary. Pair each requirement with a concrete check; include the relevant failure or unchanged behavior. Keep rationale only where it affects a decision. If the change is broad, flag what cannot be settled in a short spec. Review whether someone unfamiliar with the discussion could tell from an observation that the change succeeded.

Start from [spec.md](templates/spec.md). Keep each template’s headings as written: the content under them adapts to the feature, and a heading may be added below them, but none is renamed or removed. The title may name the feature. Preserve the stages and traceability.
