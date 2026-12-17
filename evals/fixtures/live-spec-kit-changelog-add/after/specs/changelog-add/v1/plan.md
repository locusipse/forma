# Plan

- Shape: spec-kit; version v1; status **draft**. Requirements: `spec.md`; principles: `constitution.md`.
- No existing code in the project folder; implementation language and packaging are not decided by the brief and are left to the builder, subject to P1 (no network dependency) and the contract below.

## Design and contracts

Contract: `changelog add TEXT` where TEXT is one argument. Reads and writes only `./CHANGELOG.md`. Exit 0 on success; exit 1 on empty TEXT with a message on standard error.

| Design ID | Requirement ID | Principle | Choice and trade-off |
|---|---|---|---|
| D1 | PRD-R3 | P2 | Validate TEXT first, before any file access. Empty TEXT writes to stderr, exits 1; nothing is opened for writing, so an existing file is untouched and a missing file is not created. Trade-off: whitespace-only TEXT handling is open (Q4); the check is literal emptiness until answered. |
| D2 | PRD-R1, PRD-R4 | P2, P3 | Treat the file as a list of lines with their original terminators. Find the line equal to `## Unreleased` (A4). The section ends at the next line starting with `## ` or at end of file. Insert the new line after the last non-blank line of the section (A2); write every other line back unchanged. Trade-off: no Markdown parser, so no normalisation, at the cost of simple heading detection (Q8). |
| D3 | PRD-R2 | P2, P3 | If the file is absent, write `## Unreleased\n\n- TEXT\n` (A1). Trade-off: layout provisional (Q2). |
| D4 | PRD-R4 | P2 | Read and write bytes, not decoded text with newline translation, so tabs, trailing spaces and line endings survive. The new line uses `\n` (Q6). |
| D5 | PRD-R5 | P1, P3 | No clock, random, locale, user or path values in the output; no network calls or network-capable dependencies. |
| D6 | PRD-R1, PRD-R4 | P2 | Write the result to a temporary file in the same folder and rename it over `CHANGELOG.md`, so a failure leaves the original intact. Trade-off: slightly more code; nothing extra remains afterwards. (Design addition beyond the brief, justified by R4.) |

## Principle checks

- P1 Offline: D5; checked by AC5b.
- P2 Plain Markdown: D2, D3, D4 touch only `CHANGELOG.md`, with no metadata added; AC1, AC4.
- P3 Deterministic: D2 to D5; AC5a. Idempotence reading is open (Q1); no design choice depends on it yet. If Q1 is answered "idempotent", D2 needs a duplicate-entry rule and PRD-R1 changes.
- No plan choice found that conflicts with a principle.
