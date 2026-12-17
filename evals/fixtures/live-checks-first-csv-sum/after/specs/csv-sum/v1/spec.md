# Spec

Shape: checks-first. Version: v1. Status: **draft** (open questions below). Predecessor: none.
Checks: `checks.md` in this directory.

Source brief (operator statement, this run, the engineer's wording):

> `csvsum FILE COLUMN` prints the sum of the numbers in the named column of a CSV file that has a header row. COLUMN is a header name. A blank cell counts as zero. A cell that is not a number makes the command print `error: row N: not a number` to standard error, print nothing to standard output and exit with status 1, where N counts data rows from 1. An unknown column or a missing file exits with status 2. A file with a header and no data rows prints 0.

## Requirements derived from checks

| Requirement ID | Source | Observable behavior | Check IDs |
|---|---|---|---|
| PRD-R1 | brief, sentence 1 | `csvsum FILE COLUMN` prints the sum of the numeric values in the column whose header equals COLUMN, then exits 0. Only that column is read. | TEST-1, TEST-2, TEST-10, TEST-11 |
| PRD-R2 | brief, "blank cell counts as zero" | A blank cell in the column contributes 0; a column of only blanks sums to 0. | TEST-3, TEST-4 |
| PRD-R3 | brief, "not a number" | A non-numeric, non-blank cell in the column makes stdout empty, stderr exactly `error: row N: not a number`, exit 1. | TEST-5, TEST-6 |
| PRD-R4 | brief, "N counts data rows from 1" | N is the 1-based index among data rows (header excluded) of the first offending row. (First-offender is an assumption, A1.) | TEST-5, TEST-6 |
| PRD-R5 | brief, "unknown column" | A COLUMN that matches no header exits 2 with empty stdout. | TEST-8 |
| PRD-R6 | brief, "missing file" | A FILE that does not exist exits 2 with empty stdout. | TEST-9 |
| PRD-R7 | brief, last sentence | A file with a header and no data rows prints `0`, exit 0. | TEST-7 |

## Coverage and uncovered intent

Every requirement has at least one check, and every check maps to a requirement (TEST-1..TEST-11 all appear above).

Assumptions (not stated in the brief; each is exercised by a check and should be confirmed):

- A1: with several bad cells, the first one is reported (TEST-5). The brief only says "a cell".
- A2: negative integers are numbers (TEST-10).
- A3: the sum is printed followed by a newline; checks compare with command-substitution, which strips trailing newlines, so the trailing newline itself is not pinned.
- A4: a non-numeric cell in a column other than the named one is ignored (TEST-11).

Open questions (unanswered; nobody could be asked in this run). None is covered by a check, so a builder may choose freely until they are answered.

- Q1: What counts as "a number" beyond integers: decimals (`1.5`), exponents (`1e3`), `nan`/`inf`, a leading `+`, surrounding whitespace, thousands separators? And how is a non-integer sum printed (`3`, `3.0`, `3.00`)? This changes acceptance results, so the checks use integers only.
- Q2: Is a whitespace-only cell (`" "`) blank (zero) or not a number?
- Q3: CSV dialect: are quoted fields (`"1"`, `"a,b"`), embedded newlines, CRLF line endings, a UTF-8 BOM and other delimiters supported?
- Q4: A data row shorter than the header (missing cell for the column): blank (zero) or an error? A row longer than the header?
- Q5: Duplicate header names: first match, last match, or an error?
- Q6: Header matching: exact and case-sensitive, or trimmed/case-insensitive?
- Q7: A completely empty file (no header line): exit 2, exit 1, or print 0?
- Q8: Precedence when several errors apply (for example a bad cell and an unknown column cannot both occur, but a missing file with an unknown column is already exit 2 either way). Does a bad cell found before the sum completes always win over a later condition? Also: wrong argument count and unreadable-but-existing file (a directory, no permission) have no stated exit status.
- Q9: Any message text expected on stderr for exit 2? TEST-8 and TEST-9 check only stdout and status.
- Q10: Magnitude and precision: should very large sums overflow, use arbitrary precision, or error?

## Review

Version reviewed: v1 (draft), reviewed by the author only; no independent or operator review took place.

Walk requirement to check: PRD-R1..R7 each map to the listed checks. Walk check to requirement: TEST-1..11 each appear in at least one row. All cited IDs are defined in this version. No duplicate IDs, and no contradictions found.

Discrimination review: each check was considered against a plausible wrong implementation (listed at the end of `checks.md`); TEST-5 uses two bad cells so first versus last differs, TEST-2 uses a column that is neither the first-summing nor equal sums with the other column (6 vs 60), and TEST-6 pins the row base.

Limits: no check was exercised, since there is no implementation and the shell was denied, so the red or green state is unverified. The checks themselves were not run to confirm they pass on a correct implementation.

Result: not finished. The spec stays draft until Q1 and Q2 (which change acceptance results) are answered and the checks are run against a build.
