# Retry command

Baseline v1. Source S1 is the operator's retry-command brief. The operator approved the requirements. This is the first version; the project directory was empty.

## Problem and sources

The user wants a failing command run again without writing a loop. The acceptance boundary is what `retry` writes, the status it exits with and how often the command runs. Waiting between attempts is outside this brief.

| Requirement ID | Observable result | Source | Acceptance scenario |
|---|---|---|---|
| PRD-R1 | `retry N cmd` runs cmd up to N times and stops at the first success | S1 | Given a command that fails twice and then succeeds, when run with N 3, then it ran three times and retry exits 0 |
| PRD-R2 | `attempt K of N` is written to standard error before each attempt | S1 | Given N 2 and a command that always fails, when run, then standard error holds `attempt 1 of 2` and `attempt 2 of 2` in that order |
| PRD-R3 | When every attempt fails, retry exits with the status of the last attempt | S1 | Given a command that exits 7, when run with N 2, then retry exits 7 |
| PRD-R4 | A count that is not a positive whole number prints one usage line to standard error, exits 2 and runs nothing | S1 | Given N 0, abc or -1, when run, then one usage line appears, the status is 2 and the command left no trace |
| PRD-R5 | The command's own output passes through unchanged | S1 | Given a command that prints to both streams, when run, then those bytes appear on the same streams |

## Requirements and acceptance scenarios

- PRD-R1 Stop at the first success. A command that succeeds on its first run is run once.
- PRD-R2 Number each attempt out of N on standard error, before the attempt starts.
- PRD-R3 Report the last attempt's status; earlier statuses are not reported.
- PRD-R4 Validate the count before any attempt. The usage line is one line.
- PRD-R5 Add nothing to the command's standard output and no text to its standard error beyond the attempt lines.
