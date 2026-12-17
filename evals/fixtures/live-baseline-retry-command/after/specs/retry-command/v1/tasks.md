# Tasks

Shape: baseline. Version: v1 (DRAFT).

## Tasks, dependencies and shared paths

| Task ID | Depends on | Cites | Touches | Checks |
|---|---|---|---|---|
| T-001 | none | PRD-R1 | LAY-2 (harness skeleton), LAY-3 | none of its own; its checks are used by T-002 and T-003 |
| T-002 | T-001 | PRD-R4, PRD-R6, TS-1 | LAY-1, LAY-2 | TEST-7, TEST-9 |
| T-003 | T-002 | PRD-R1, PRD-R2, PRD-R3, PRD-R5, TS-2, TS-3, TS-4 | LAY-1, LAY-2 | TEST-1, TEST-2, TEST-3, TEST-4, TEST-5, TEST-6, TEST-8 |

Common checks: running `sh tests/retry.test.sh` in full after the last task must pass (TEST-1 to TEST-9).

Withdrawn IDs: none.

## Task graph

```
T-001 --> T-002 --> T-003
```

No cycle. Shared paths: LAY-1 (`bin/retry`) and LAY-2 (`tests/retry.test.sh`) are touched by both T-002 and T-003, so these two cannot run in parallel. T-001 shares LAY-2 with them and must finish first. No task can run in parallel; the feature is small.

## Review

Version reviewed: v1 (draft).

Checks done by the author (no independent or operator review occurred):
- Requirements to tasks: PRD-R1 (T-001, T-003), R2 (T-003), R3 (T-003), R4 (T-002), R5 (T-003), R6 (T-002). No orphan requirement. The no-delay exclusion is explained in prd.md.
- Requirements to checks: each of PRD-R1..R6 has a row in testing-spec.md. Each of TEST-1..9 maps back to a requirement and belongs to a task (TEST-1..4, 5, 6, 8 to T-003; TEST-7, 9 to T-002).
- Paths: LAY-1..3 are all new paths in an empty project; none is unknown. Every cited TS-1..4 is defined in tech-spec.md.
- Graph: no cycle.
- Wrong-implementation walk: see the last paragraph of testing-spec.md.

Remaining questions (cause of DRAFT status): OQ-1 missing command, OQ-2 `+3`/`03`/huge counts, OQ-3 usage text, OQ-4 stdin on retries. See prd.md. Nobody could be asked during this run, so none was answered. Not marked finished.
