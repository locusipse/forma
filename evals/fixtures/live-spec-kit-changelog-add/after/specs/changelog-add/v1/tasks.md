# Tasks

- Shape: spec-kit; version v1; status **draft**.

## Ordered tasks and acceptance references

| Task ID | Prerequisites | Design and requirement IDs | Verification |
|---|---|---|---|
| T1 | none | D1, PRD-R3 | Write AC3a and AC3b as failing tests first; then implement empty-TEXT validation. Both pass. |
| T2 | T1 | D3, PRD-R2 | Implement creation of a missing file. AC2 passes; AC3b still passes. |
| T3 | T2 | D2, D4, PRD-R1, PRD-R4 | Implement the byte-preserving insert under `## Unreleased`. AC1 and AC4 pass. |
| T4 | T3 | D6, PRD-R1, PRD-R4 | Switch to write-then-rename. AC1, AC3a, AC4 still pass; no stray files remain in the folder after a run. |
| T5 | T3 | D5, PRD-R5 | Add the determinism and offline checks. AC5a (with a pause between runs) and AC5b pass. |
| T6 | T5 | Q1 to Q8 | When answers arrive, update `spec.md` in a new version, add checks for each answered question, and revise D2 to D6 as needed. |

## Review

Version reviewed: v1 (draft). Review by the author only; no independent or operator review occurred.

Traceability walk:
- Forward: PRD-R1 → AC1; PRD-R2 → AC2; PRD-R3 → AC3a, AC3b; PRD-R4 → AC1, AC4; PRD-R5 → AC5a, AC5b. Every requirement traces to the brief (feature paragraph, P1 to P3) and has a check. D1 to D6 each cite a requirement and a principle; T1 to T5 cite design and requirement IDs; every cited ID is defined once in this version.
- Backward: every AC maps to a requirement. No requirement or check lacks a source. D6 (atomic rename) is the one addition beyond the brief and is flagged as such.
- Contradictions: none found. One tension: P3 wording versus appending (Q1).
- Wrong-implementation probes: sorting entries (AC1), appending at end of file (AC1), inserting at section top (AC1), normalising whitespace or blank lines (AC4), creating or touching the file on empty TEXT (AC3a, AC3b), writing a timestamp (AC5a), exiting 0 on empty TEXT (AC3a). Weak spot: AC5b relies on a sandbox without network and only catches network use that fails or hangs offline; reviewing dependencies (D5) backs it up.
- Not checkable: the provisional bytes in AC2 depend on A1/Q2.

Remaining open questions: Q1 to Q8 in `spec.md`. Q1 (idempotence reading), Q2 (new-file layout) and Q3 (missing heading) can change an acceptance result, so this version stays **draft** rather than finished.
