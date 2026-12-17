---
name: interview
description: Use Forma Interview to elicit decisions from an engineer and turn their answers into a traceable feature specification.
---

# Interview

Follow the shared [authoring, review and version rules](../../references/authoring.md).

Start with the highest-impact ambiguity. Ask one focused question at a time, adapting the next question to the actual answer. Reuse answers already present in the brief or prior conversation. Distinguish quoted decisions from inference in `interview.md`. Stop eliciting when user, outcome, boundaries, failure behavior and acceptance can be specified. If the engineer is unavailable and an answer matters, return the unanswered question and a draft. Produce `spec.md` with each requirement linked to a decision and a check. Verify that the spec preserves the engineer’s answers without inventing consent.

Start from [interview.md](templates/interview.md), [spec.md](templates/spec.md). Keep each template’s headings as written: the content under them adapts to the feature, and a heading may be added below them, but none is renamed or removed. The title may name the feature. Preserve the stages and traceability.
