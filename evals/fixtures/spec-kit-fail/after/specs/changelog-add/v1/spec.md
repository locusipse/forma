# Changelog add spec

## User scenarios

| Requirement ID | User scenario | Acceptance check |
|---|---|---|
| PRD-R1 | A maintainer adds an entry to a file that has an Unreleased heading | With entries `- a` under `## Unreleased`, `changelog add b` leaves `- a` then `- b` there and every other byte unchanged |
| PRD-R2 | A maintainer adds the first entry in a folder with no changelog | The file is created holding `## Unreleased` and `- b` |
| PRD-R3 | A maintainer runs it with empty text | A message on standard error, exit 1, the file's bytes unchanged |

## Requirements and acceptance

- PRD-R1 Append `- TEXT` after the last entry under `## Unreleased` and change nothing else.
- PRD-R2 Create `CHANGELOG.md` with the heading first when the file is missing.
- PRD-R3 Refuse empty text without touching the file.

Open ambiguity resolved: where the entry goes when the heading has no entries yet. It goes directly under the heading.
