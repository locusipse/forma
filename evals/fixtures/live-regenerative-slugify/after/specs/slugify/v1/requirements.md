# Requirements

Shape: regenerative. Version: v1 (DRAFT). Source: [clauses.md](clauses.md).

## Canonical requirements and clause mapping

| Requirement ID | Source clauses | Canonical behavior |
|---|---|---|
| PRD-R1 | C1 | For every input string, the result matches `^[a-z0-9-]+$`. |
| PRD-R2 | C2 | Each accented Latin letter in the set fixed by OQ2 is replaced by its unaccented ASCII base letter before other characters are judged. At minimum é -> e. |
| PRD-R3 | C3 | Each maximal run of one or more characters that are neither `[a-z0-9]` nor mapped by PRD-R2 (nor, per OQ1, uppercase letters) becomes exactly one hyphen. Hyphens in the input are such characters. |
| PRD-R4 | C4 | The result's first and last character is never `-`. |
| PRD-R5 | C5 | If, after PRD-R2/R3/R4, no letter or digit remains (empty, whitespace, punctuation only, non-Latin only), the result is exactly `untitled`. |
| PRD-R6 | C6 | Result length <= 60. Longer results are cut at 60 characters, then trailing hyphens are removed (assumption, OQ4). `untitled` is exempt from nothing: it is 8 characters. |
| PRD-R7 | C7 | The result depends only on the title argument: no I/O, global or module state, clock, randomness, locale, environment; the argument is not mutated. |
| PRD-R8 | C8 | For every title, the result equals the result of the frozen reference behavior; any regeneration must reproduce a pinned golden corpus byte for byte. |

## Assumptions

- A1: Input is a string; behavior for non-strings is out of scope (not stated by the source).
- A2: Order of operations is map accents, then collapse, then trim, then cut, then trim trailing hyphens, then `untitled` fallback. The source implies it but does not state it.

## Contradiction check

PRD-R6 versus PRD-R4: cutting can expose a hyphen at position 60; resolved by trimming after the cut. PRD-R8 versus any improvement (e.g. widening PRD-R2's set): a widening changes old results and is forbidden unless a new version records an explicit decision.
