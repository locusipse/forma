# Shopping list export

The example brief asks for a UTF-8 plain-text export of a shopping list.
Preserve insertion order and duplicates, append LF to each entry and produce
zero bytes for an empty list. The command is `groceries export`.

Follow the initial [Baseline PRD](specs/shopping-list-export/v1/prd.md),
the [Lightweight regeneration](specs/shopping-list-export/v2/spec.md),
the [amended Baseline checks](specs/shopping-list-export/v3/testing-spec.md)
and the [finished Lightweight version](specs/shopping-list-export/v4/spec.md).
The amendment uses an input whose insertion order differs from bytewise sort
order. All earlier versions remain available for comparison.
