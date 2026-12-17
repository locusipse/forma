# Proposed layout

The directory contains no prior implementation. The following paths are proposed for a new CLI. The specification assumes a single command implementation can own both dispatch and serialization.

## Paths, responsibilities and design citations

| Layout ID | Path | Responsibility | Design or requirement ID |
|---|---|---|---|
| LAY-1 | `bin/groceries` | The command: dispatch and serialization | TS-1, TS-2 |
| LAY-2 | `tests/export` | Exercises the command and compares the exported bytes | TS-1, TS-2 |
