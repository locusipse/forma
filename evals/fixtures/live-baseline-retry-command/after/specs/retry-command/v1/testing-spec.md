# Testing Spec

Shape: baseline. Version: v1 (DRAFT). Checks run with `sh tests/retry.test.sh` from the project root. Each check uses a fresh temporary directory, captures standard output and standard error to separate files, and compares exact bytes.

## Checks, failure cases and coverage

| Requirement ID | Check ID | Fixture and action | Expected result |
|---|---|---|---|
| PRD-R1 | TEST-1 | `retry 3 flaky c 2` | Status 0. Counter has 2 lines. Wrong: always running N times gives 3 lines. |
| PRD-R1 | TEST-2 | `retry 3 true` with a counting wrapper that succeeds | Status 0. Counter has exactly 1 line. |
| PRD-R1 | TEST-3 | `retry 3 flaky c 9` | Counter has exactly 3 lines (not 2, not 4). |
| PRD-R1 | TEST-4 | `retry 3 flaky c 9 "a b" ""` | Every counter line is `a b` then an empty argument, so arguments are neither split nor dropped. |
| PRD-R2 | TEST-5 | Always-failing command that writes `x` to stderr; `retry 3 ...` | Stderr is exactly `attempt 1 of 3\nx\nattempt 2 of 3\nx\nattempt 3 of 3\nx\n`. |
| PRD-R3 | TEST-6 | Command exits 5, 6, 7 on successive attempts (counter-driven); `retry 3 ...` | Status 7. |
| PRD-R4 | TEST-7 | For each count in `0`, `-1`, `abc`, `1.5`, `2x`, `''`: `retry <count> flaky c 1` | Status 2. Stderr is exactly one line. Stdout empty. Counter file absent. |
| PRD-R5 | TEST-8 | Command prints `out` (no newline) to stdout and `err\n` to stderr, exits 0; `retry 2 ...` | Stdout is exactly `out`. Stderr is exactly `attempt 1 of 2\nerr\n`. |
| PRD-R6 | TEST-9 | `retry 3` and `retry` with no arguments | Status 2. Stderr is exactly one line. Stdout empty. |

Coverage: PRD-R1 TEST-1..4; PRD-R2 TEST-5; PRD-R3 TEST-6; PRD-R4 TEST-7; PRD-R5 TEST-8; PRD-R6 TEST-9. Every requirement has a row. Nothing checks OQ-1 to OQ-4 outcomes beyond TEST-9 (assumed).

Why these pass only for a correct build: TEST-1 vs TEST-3 distinguish "stop at first success" from "always run N"; TEST-6 uses three distinct statuses so first-failure, constant and max implementations fail; TEST-7 includes `0` (a likely off-by-one accept), `1.5` and `2x` (partial numeric parse); TEST-8 uses no trailing newline to catch any re-printing of output.
