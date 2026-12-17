# Shopping list export

Baseline v3. Source S1 is the operator’s shopping-list export brief. The operator approved the requirements and selected UTF-8. Predecessor: specs/shopping-list-export/v1/. This amendment strengthens TEST-2 for PRD-R2 without changing the requirement. The project directory was empty.

## Problem and sources

The user wants a plain-text copy of a shopping list. The acceptance boundary is the byte stream produced by a successful export. List creation, persistence and the choice of output destination are outside this brief.

| Requirement ID | Observable result | Source | Acceptance scenario |
|---|---|---|---|
| PRD-R1 | The CLI command `groceries export` exists | S1 | Given a list containing tea, when the user invokes the command, then the export contains the text tea followed by LF |
| PRD-R2 | Entries are exported in insertion order | S1 | Given tea then apples were inserted, when the user exports, then tea precedes apples |
| PRD-R3 | Duplicate entries are preserved | S1 | Given Tea was inserted twice, when the user exports, then two Tea entries appear |
| PRD-R4 | Plain text is encoded as UTF-8 | S1 | Given an entry that reads café, when the user exports, then its bytes are 63 61 66 c3 a9 followed by LF |
| PRD-R5 | Each item is terminated with LF | S1 | Given two entries containing A and B, when the user exports, then the exact bytes are 41 0a 42 0a |
| PRD-R6 | An empty list exports as zero bytes | S1 | Given the list is empty, when the user exports, then the exported length is zero |

## Requirements and acceptance scenarios

- PRD-R1 Provide the CLI command `groceries export`.
- PRD-R2 Preserve insertion order.
- PRD-R3 Preserve duplicate entries.
- PRD-R4 Encode plain text using UTF-8.
- PRD-R5 Terminate each item with LF.
- PRD-R6 Export an empty list as zero bytes.

The acceptance scenario of each requirement is in the table above and is checked byte for byte in `testing-spec.md`.
