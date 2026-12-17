# Changelog add plan

## Design and contracts

| Design ID | Requirement ID | Principle | Choice and trade-off |
|---|---|---|---|
| DES-1 | PRD-R1, PRD-R2 | PRIN-1, PRIN-2 | Read the whole file, find the heading line, insert after the last list line of that section, write the file back; simple, and the rest is kept byte for byte |
| DES-2 | PRD-R3 | PRIN-3 | Check the text before opening the file, so a refusal cannot change it; the refusal needs no clock or random value |

## Principle checks

PRIN-1: DES-1 and DES-2 touch only the one file. PRIN-2: the only written text is a list line and, for a new file, the heading. PRIN-3: no design writes a time or random value. No choice conflicts with a principle.
