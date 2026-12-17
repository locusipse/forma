---
name: checks-first
description: Use Forma’s checks-first method when acceptance can be expressed as executable examples before drafting requirements.
---

# Checks First

Follow the shared [authoring, review and version rules](../../references/authoring.md).

Begin with an executable acceptance contract for the public interface. Put exact fixture setup, command or test code, expected output and cleanup in fenced blocks in `checks.md`. Give each check a TEST ID. Include a positive case and a discriminating negative or boundary case when relevant. When a target is missing, distinguish an expected red check from an environment failure. Record whether each check was actually exercised. Then derive `spec.md` from the checks and the brief. Connect every requirement to a check and identify intent the checks have missed. A shape supplies the contract; implementation belongs to the build phase.

Start from [checks.md](templates/checks.md), [spec.md](templates/spec.md). Keep each template’s headings as written: the content under them adapts to the feature, and a heading may be added below them, but none is renamed or removed. The title may name the feature. Preserve the stages and traceability.
