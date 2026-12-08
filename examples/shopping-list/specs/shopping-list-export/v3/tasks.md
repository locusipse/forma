# Tasks

| Task | Work | Depends on | Design | Touches | Checks |
|---|---|---|---|---|---|
| T-001 | Implement dispatch and the writer | none | TS-1, TS-2 | LAY-1 | TEST-1 through TEST-6 |
| T-002 | Run byte comparisons through the implemented command | T-001 | TS-1, TS-2 | LAY-2 | TEST-1 through TEST-6 |

The graph is T-001 → T-002. The tasks write different paths. The second uses the first task’s executable.

## Review

Baseline v3 finished after author review. S1 supplies all six requirements. Each maps to one check and every check cites a requirement. The proposed paths cover both tasks. The graph has no cycle.

Counterexamples considered for TEST-1 through TEST-6 respectively: missing command fails invocation; reversed traversal and bytewise sorting both return apples first; deduplication loses a line; Latin-1 writes e9; omitting the last LF loses the final 0a; a blank line has length one. No open acceptance questions within the byte-content boundary. The operator approved S1. The author reviewed these documents.
