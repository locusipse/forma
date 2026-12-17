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

## Which wrong outputs do the checks catch?

From the Forma checkout, run `python3 tests/test_shopping_list.py`. It reads
the insertions and expected bytes from all four published acceptance
tables and reports the check IDs that reject each alternative exporter.
The control emits the entries in order as UTF-8 with an LF after each entry.
The baseline versions keep the Baseline templates' headings and tables, and
the model-free grader of the shapes (`python3 -m unittest discover -s evals -t .`)
passes them.

Five of the six faulty exporters fail at least one v1 check. The one that
passes sorts entries by their UTF-8 bytes. In v1, `Tea` already sorts before
`apples`, so TEST-2 accepts both insertion order and sorted order. In v3,
`tea` sorts after `apples`. TEST-2 now rejects the sorted output, and the
control still passes every row. Reversing the entries fails in both versions.

The replay also reads the Lightweight checks from v2 and v4. For each
regeneration, all six check IDs retain their requirement IDs, input sequence
and expected bytes. Lightweight v2 therefore inherits the sorting blind
spot from v1, and v4 preserves the amendment from v3.

When reviewing a check, name the plausible fault, run it on the fixture,
and record which observation distinguishes it from the intended behavior.
Here that observation is the complete byte sequence. Command availability
and exit status need a separate check against a real CLI. The six faults
exercise this example and give no overall score for a shape.
