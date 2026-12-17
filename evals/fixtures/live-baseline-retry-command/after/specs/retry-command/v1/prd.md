# Prd

Shape: baseline. Version: v1 (DRAFT: open questions OQ-1 to OQ-4 remain). Predecessor: none.
Source brief: the engineer's operator statement for `retry` (cited as "brief"). The project folder held no code or spec when this was written, so nothing here is observed behavior. Everything is requested behavior.

## Problem and sources

`retry N command [args...]` runs `command` again when it fails, up to N attempts.

| Requirement ID | Observable result | Source | Acceptance scenario |
|---|---|---|---|
| PRD-R1 | The command runs with its arguments intact, at most N times. It stops at the first attempt that exits 0, and `retry` then exits 0. | brief: "runs the curl command up to three times and stops at the first success" | S1, S2, S3 |
| PRD-R2 | Before each attempt, `attempt K of N` plus a newline is written to standard error. K counts from 1. | brief: "prints `attempt K of N` to standard error" | S4 |
| PRD-R3 | When every attempt fails, `retry` exits with the exit status of the last attempt. | brief: "exits with the status of the last attempt" | S5 |
| PRD-R4 | If N is not a positive whole number, `retry` writes exactly one usage line to standard error, exits 2, and runs nothing. | brief: "anything else prints one usage line ... exits with status 2 without running anything" | S6 |
| PRD-R5 | The command's standard output and standard error pass through unchanged. `retry` adds only the `attempt K of N` lines, and writes nothing to standard output. | brief: "own output passes through unchanged" | S7 |
| PRD-R6 | If no command is given (`retry 3`, or `retry` alone), the usage rule of PRD-R4 applies. | ASSUMPTION: not in brief, derived from "anything else" (see OQ-1) | S8 |

Excluded: waiting or backoff between attempts (brief: out of scope). No requirement and no task covers it. A builder must not add a delay.

## Requirements and acceptance scenarios

Fixture `flaky <counter-file> <succeed-on>` (defined in LAY-3) appends one line to the counter file per invocation. It exits 0 on the invocation whose number equals `succeed-on`, and exits 1 on the others.

- **S1 (PRD-R1)**: Given `flaky` set to succeed on invocation 2, when `retry 3 flaky c 2` runs, then the exit status is 0 and the counter file has 2 lines.
- **S2 (PRD-R1)**: Given a command that always succeeds, when `retry 3` runs it, then it runs once (1 counter line) and the exit status is 0.
- **S3 (PRD-R1)**: Given `flaky` set to succeed on invocation 9, when `retry 3 flaky c 9 "a b" ""` runs, then the counter file has exactly 3 lines, and the command received its arguments `a b` (one argument) and the empty string unchanged.
- **S4 (PRD-R2)**: Given a command that always fails and writes `x` to standard error, when `retry 3` runs it, then standard error is exactly `attempt 1 of 3`, `x`, `attempt 2 of 3`, `x`, `attempt 3 of 3`, `x`, one per line in that order. The attempt line comes before that attempt's own output.
- **S5 (PRD-R3)**: Given a command whose attempts exit 5, 6, then 7, when `retry 3` runs it, then the exit status is 7. A wrong implementation that returns the first failure (5), a constant 1, or the maximum would fail here.
- **S6 (PRD-R4)**: Given each count in `0`, `-1`, `abc`, `1.5`, `2x`, and the empty string, when `retry <count> flaky c 1` runs, then the exit status is 2, standard error holds exactly one line, standard output is empty, and the counter file does not exist.
- **S7 (PRD-R5)**: Given a command that writes `out` with no trailing newline to standard output and `err` to standard error, then exits 0, when `retry 2` runs it, then captured standard output is byte-identical to `out`, and standard error is `attempt 1 of 2` plus a newline, then `err`.
- **S8 (PRD-R6)**: Given no command, when `retry 3` runs, then the exit status is 2 and standard error holds exactly one line. The same holds for `retry` with no arguments.

## Open questions

- **OQ-1**: Is a missing command a usage error (exit 2)? PRD-R6 assumes yes. No answer was available.
- **OQ-2**: Are counts with a leading `+` or leading zeros (`+3`, `03`) accepted? Counts too large for shell arithmetic (e.g. 99999999999999999999)? This draft's design (TS-1) accepts only digits with a nonzero value and leaves the others undecided. No acceptance check covers them until this is answered.
- **OQ-3**: What is the exact usage line text? This draft only requires that it is one line and begins with `usage:`. The wording is a builder's choice until answered.
- **OQ-4**: Does the command inherit `retry`'s standard input on every attempt? A command that reads input will find it consumed after attempt 1. This draft makes no promise and has no check.
