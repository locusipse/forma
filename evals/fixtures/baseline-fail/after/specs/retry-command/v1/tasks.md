# Tasks

## Tasks, dependencies and shared paths

| Task ID | Depends on | Cites | Touches | Checks |
|---|---|---|---|---|
| T-001 | T-002 | TS-1, TS-2, TS-3 (PRD-R1 through PRD-R5) | LAY-1 | TEST-1 through TEST-6 |
| T-002 | T-001 | TS-1, TS-2, TS-3 | LAY-2 | TEST-1 through TEST-6 |

## Task graph

T-001 then T-002. The tasks write different paths; T-002 runs the executable T-001 wrote, so they are not parallel.

## Review

Baseline v1 finished after author review. S1 supplies all five requirements, each has a scenario and a check, and each check cites a requirement. Every task cites a design, a layout path and checks; the graph has no cycle. No open questions within the brief.
