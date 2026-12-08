# Acceptance checks

For each row seed a fresh list in the stated sequence, invoke `groceries export`, require success and compare the complete exported bytes. Hex pairs represent octets.

| Defined check | Covers | Insertions | Expected hex |
|---|---|---|---|
| TEST-1 | PRD-R1 | tea | 74 65 61 0a |
| TEST-2 | PRD-R2 | tea, apples | 74 65 61 0a 61 70 70 6c 65 73 0a |
| TEST-3 | PRD-R3 | Tea, Tea | 54 65 61 0a 54 65 61 0a |
| TEST-4 | PRD-R4 | café (final character U+00E9) | 63 61 66 c3 a9 0a |
| TEST-5 | PRD-R5 | A, B | 41 0a 42 0a |
| TEST-6 | PRD-R6 | no entries | empty |
