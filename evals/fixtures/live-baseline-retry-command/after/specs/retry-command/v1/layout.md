# Layout

Shape: baseline. Version: v1 (DRAFT). The project folder was empty, so every path below is new (to be created), none observed.

## Paths, responsibilities and design citations

| Layout ID | Path | Responsibility | Design or requirement ID |
|---|---|---|---|
| LAY-1 | `bin/retry` | The executable `sh` script: validation, attempt loop, status handling. | TS-1, TS-2, TS-3, TS-4 |
| LAY-2 | `tests/retry.test.sh` | Runs TEST-1 to TEST-9 against `bin/retry`, in temporary directories, and exits non-zero if any fails. | TS-1, TS-2, TS-3, TS-4 |
| LAY-3 | `tests/fixtures/flaky.sh` | Fixture command `flaky <counter-file> <succeed-on> [args...]`: appends its arguments as one line to the counter file, exits 0 on the invocation numbered `succeed-on`, else 1. | PRD-R1 (test support for the scenarios) |
