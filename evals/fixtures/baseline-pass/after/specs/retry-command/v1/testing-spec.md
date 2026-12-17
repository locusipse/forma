# Testing Spec

## Checks, failure cases and coverage

| Requirement ID | Check ID | Fixture and action | Expected result |
|---|---|---|---|
| PRD-R1 | TEST-1 | A stub that fails on runs 1 and 2 and succeeds on run 3; `retry 3 stub` | Exit 0 and the stub's run counter is 3 |
| PRD-R1 | TEST-2 | A stub that always succeeds; `retry 3 stub` | Exit 0 and the run counter is 1 |
| PRD-R2 | TEST-3 | A stub that always fails; `retry 2 stub` | Standard error is exactly `attempt 1 of 2` and `attempt 2 of 2`, each with a newline |
| PRD-R3 | TEST-4 | A stub that exits 7; `retry 2 stub` | Exit 7 and the run counter is 2 |
| PRD-R4 | TEST-5 | `retry 0 stub`, `retry abc stub`, `retry -1 stub` with a stub that records its runs | Each: one line on standard error, exit 2, run counter 0 |
| PRD-R5 | TEST-6 | A stub that writes `out` to standard output and `err` to standard error and succeeds; `retry 1 stub` | Standard output is `out` and standard error is `attempt 1 of 1` then `err` |
