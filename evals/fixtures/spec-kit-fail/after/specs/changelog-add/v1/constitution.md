# Changelog constitution

Spec Kit v1. Source S1 is the operator's brief with its three project principles. No predecessor.

## Principles and source decisions

| Principle ID | Source | Constraint on this feature |
|---|---|---|
| PRIN-1 | S1, offline | The command reads and writes only `CHANGELOG.md` and needs no network |
| PRIN-2 | S1, plain Markdown | The file stays Markdown that a person can edit; the command adds only a list line |
| PRIN-3 | S1, deterministic | The same command on the same file gives the same bytes; no time or random value is written |
