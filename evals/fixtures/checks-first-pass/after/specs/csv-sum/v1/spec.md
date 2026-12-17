# csvsum spec

## Requirements derived from checks

| Requirement ID | Source | Observable behavior | Check IDs |
|---|---|---|---|
| PRD-R1 | S1, TEST-1 | The command prints the sum of the named column, found by header name | TEST-1 |
| PRD-R2 | S1, TEST-2 | A blank cell counts as zero | TEST-2 |
| PRD-R3 | S1, TEST-3 | A cell that is not a number: nothing on standard output, `error: row N: not a number` on standard error, exit 1, N counted from 1 over data rows | TEST-3 |
| PRD-R4 | S1, TEST-4 | A file with a header and no data rows prints 0 | TEST-4 |
| PRD-R5 | S1, TEST-5 | An unknown column or a missing file exits 2 | TEST-5 |

## Coverage and uncovered intent

Each requirement has one check and each check serves one requirement. The brief does not say what to print for a file with no header row, so no check covers it. It is recorded as an open question.

## Review

Checks-first v1 reviewed against the brief and the five checks. The checks are written before any implementation. Open question: a file with no header row.
