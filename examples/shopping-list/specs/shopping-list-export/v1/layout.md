# Proposed layout

The directory contains no prior implementation. The following paths are proposed for a new CLI. The specification assumes a single command implementation can own both dispatch and serialization.

- LAY-1 `bin/groceries` implements TS-1 and TS-2.
- LAY-2 `tests/export` exercises TS-1 and TS-2 through the command.
