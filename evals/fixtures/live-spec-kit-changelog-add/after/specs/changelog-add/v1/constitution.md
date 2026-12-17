# Constitution

- Shape: spec-kit
- Version: v1 (status: **draft**, open questions remain; see `tasks.md` Review)
- Source brief: operator statement in the run request ("Project principles ... Feature: `changelog add TEXT` ..."). The project folder held no prior spec or code. No predecessor version.

## Principles and source decisions

| Principle ID | Source | Constraint on this feature |
|---|---|---|
| P1 Offline | Brief: "everything runs offline" | The command uses no network, no remote service, no download. It must work with networking disabled. |
| P2 Plain editable Markdown | Brief: "files stay plain Markdown that a person can edit" | `CHANGELOG.md` is the only store. No sidecar, index, binary or front-matter metadata is added. Output is ordinary Markdown a person can keep editing. |
| P3 Deterministic bytes | Brief: "running the same command twice on the same file gives the same bytes, so nothing generated contains a time or a random value" | The resulting file is a pure function of the starting file (or its absence) and TEXT. No timestamp, date, random id or environment-derived value is written. See Q1 for how "twice" is read. |

## Notes

- P3 is read as determinism: two runs of the same command from byte-identical starting states give byte-identical results. It is not read as idempotence (the second run adding nothing); see Q1.
