# slugify clauses

Regenerative v1. Source S1 is the specification of `slugify(title)` in the operator's brief. No predecessor.

## Source specification

| Clause ID | Source passage or decision | Meaning |
|---|---|---|
| CL-1 | S1 item 1 | The result has only lowercase ASCII letters, digits and hyphens |
| CL-2 | S1 item 2 | An accented Latin letter becomes its unaccented ASCII letter |
| CL-3 | S1 item 3 | Any run of other characters becomes one hyphen |
| CL-4 | S1 item 4 | The result neither starts nor ends with a hyphen |
| CL-5 | S1 item 5 | A title that leaves nothing gives `untitled` |
| CL-6 | S1 item 6 | At most 60 characters, cut without a trailing hyphen |
| CL-7 | S1 item 7 | The function is pure |
| CL-8 | S1 item 8 | The result for a title never changes |

## Numbered clauses

CL-1 to CL-8 are the eight numbered items of the source, in order, each kept whole.
