# slugify requirements

## Canonical requirements and clause mapping

| Requirement ID | Source clauses | Canonical behavior |
|---|---|---|
| PRD-R1 | CL-1, CL-2 | Fold each accented Latin letter to ASCII, lowercase it, and let only a-z, 0-9 and hyphen remain |
| PRD-R2 | CL-3, CL-4 | Collapse each run of other characters to one hyphen, then strip hyphens from both ends |
| PRD-R3 | CL-5 | When the result is empty, return `untitled` |
| PRD-R4 | CL-6 | Cut the result to 60 characters, then strip a trailing hyphen |
| PRD-R5 | CL-7, CL-8 | Depend on nothing but the title, so equal titles always give equal results |
