# Acceptance checks

For each row seed a fresh list in the stated sequence, invoke `groceries export`, require success and compare the complete exported bytes. The expected result is the exported octets as hex pairs, or `empty` for zero bytes.

## Checks, failure cases and coverage

| Requirement ID | Check ID | Fixture and action | Expected result |
|---|---|---|---|
| PRD-R1 | TEST-1 | Seed tea; run `groceries export` | 74 65 61 0a |
| PRD-R2 | TEST-2 | Seed tea, apples; run `groceries export` | 74 65 61 0a 61 70 70 6c 65 73 0a |
| PRD-R3 | TEST-3 | Seed Tea, Tea; run `groceries export` | 54 65 61 0a 54 65 61 0a |
| PRD-R4 | TEST-4 | Seed café (final character U+00E9); run `groceries export` | 63 61 66 c3 a9 0a |
| PRD-R5 | TEST-5 | Seed A, B; run `groceries export` | 41 0a 42 0a |
| PRD-R6 | TEST-6 | Seed no entries; run `groceries export` | empty |

Every requirement has exactly one check and every check cites one requirement.
