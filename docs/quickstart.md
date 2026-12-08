# First specification

Install the plugin using the [checkout instructions](../README.md#install-from-a-local-checkout).
Select Lightweight in a project and give it the shopping-list brief from
the [example](../examples/shopping-list/README.md). Ask for the spec under
`specs/shopping-list-export/`. Inspect its sources, IDs and expected bytes.
A check for an empty list should distinguish zero bytes from a blank line.

For a second version, invoke Baseline with the finished Lightweight document
and request regeneration. Compare the old and new files before accepting
the result. The [version guide](guides/versions.md) describes the comparison.
