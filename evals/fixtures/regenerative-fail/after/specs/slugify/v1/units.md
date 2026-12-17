# slugify units

## Replaceable units and boundaries

| Unit ID | Requirements | Inputs and interface | Preserved state | Acceptance checks |
|---|---|---|---|---|
| UNIT-1 | PRD-R1 through PRD-R4 | `slugify(title: string) -> string` | None: the function is pure; its results for every title survive regeneration | `Crème Brûlée!` gives `creme-brulee`; `--a  b--` gives `a-b`; `***` gives `untitled`; a title of 80 letters with a space at character 60 gives 59 characters and no trailing hyphen |

## Regeneration acceptance checks

A fresh implementation is equivalent when it returns the same string as the kept one for every title in the corpus of page titles, and for the four examples in the table.

## Traceability and review

Source S1 items 1 to 8 give CL-1 to CL-8; those give PRD-R1 to PRD-R5, every clause used; PRD-R1 to PRD-R5 give UNIT-1, the only unit, which has the checks above. No clause is dropped and the unit has an origin. Regenerative v1 reviewed against S1.
