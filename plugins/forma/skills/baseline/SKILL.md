---
name: baseline
description: Use Forma’s five-document baseline when an engineer wants traced requirements, design, layout, tests and tasks for a feature.
---

# Baseline

Follow the shared [authoring, review and version rules](../../references/authoring.md).

Start with the operator’s statement and repository evidence. Draft the five documents in dependency order. In `prd.md`, define PRD-R requirements and concrete Given/When/Then scenarios. In `tech-spec.md`, define TS sections citing the requirements they implement. In `layout.md`, give each touched path a LAY ID and cite its design. In `testing-spec.md`, define TEST checks and a requirement-to-check coverage table. In `tasks.md`, define T-001 style tasks with dependencies, cites, touches and checks. Show the task graph and identify shared paths that constrain parallel work. Keep withdrawn IDs visible. Check each task against the cited design, layout and tests. Check that every requirement appears in a task or has an explicit reason for exclusion, every requirement has a coverage row, and every check belongs to a task or the common checks. Report orphan requirements, unknown paths, missing checks or a cycle before final review.

Start from [prd.md](templates/prd.md), [tech-spec.md](templates/tech-spec.md), [layout.md](templates/layout.md), [testing-spec.md](templates/testing-spec.md), [tasks.md](templates/tasks.md). Keep each template’s headings as written: the content under them adapts to the feature, and a heading may be added below them, but none is renamed or removed. The title may name the feature. Preserve the stages and traceability.
