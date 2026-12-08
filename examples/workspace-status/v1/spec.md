# Changed-only workspace status

Forma Lightweight · v1 · Finished · No predecessor

## Outcome and scope

`WORKSPACE_CHANGED_ONLY=1 bash scripts/workspace.sh status` shows missing
repositories and repositories with local changes. The variable applies to
the status command, including the default invocation with no command argument.

The source brief is the operator's changed-only status request. In the current
`scripts/workspace.sh`, `entries` reads `repos.txt` in order, skips blank and
comment lines, and resolves each clone from the optional second field (with
leading tilde expansion) or from the organization directory and repository
name. `cmd_status` treats an entry as missing when its resolved path lacks a
`.git` directory. For present repositories it displays the branch, upstream
tracking information, and the number of lines from `git status --porcelain`.

| Requirement | Source | Acceptance checks |
|---|---|---|
| PRD-R1 | Operator brief on exact activation and current command dispatch | AC-1, AC-2 |
| PRD-R2 | Operator brief on clean, missing and changed repos, interpreted using the existing status count and presence check | AC-1, AC-3 |
| PRD-R3 | Operator brief on manifest order and identical line format, with current status output as reference | AC-1 |
| PRD-R4 | Operator brief on other commands | AC-4 |

## Requirements

- **PRD-R1** Apply the filter only for the exact string `1`. With the
  variable unset, empty, or set to any other string, preserve the current
  status output.
- **PRD-R2** In filtered status, omit present entries whose existing
  porcelain count is zero. Keep all missing entries and present entries
  whose count is greater than zero. Ahead/behind counts and branch state
  do not affect eligibility.
- **PRD-R3** Preserve the order emitted by `entries`. Every retained line,
  including its padding, fallback labels, count and newline, must match its
  corresponding unfiltered line byte for byte.
- **PRD-R4** Existing behavior of `setup`, `fetch`, `update`, `prs`, and
  invalid command invocations stays unchanged for every value of the variable.

## Acceptance checks

Use a temporary workspace and local Git repositories with no network. Set
`WORKSPACE_ORG_DIR` to a temporary clone directory. Use this manifest order,
with a comment before the first entry and a blank line after it. Give
`owner/z-dirty` an explicit clone path outside that directory and leave the
other entries on their default paths.

| Manifest entry | State | Baseline line fields after name |
|---|---|---|
| `owner/z-dirty` | On `main`, no upstream, one untracked file | `main`, `no upstream`, `1 changed` |
| `owner/y-clean-ahead` | On `main`, one commit ahead of a local upstream branch, empty porcelain output | `main`, `behind 0 ahead 1`, `0 changed` |
| `owner/m-missing` | No clone at the resolved path | `missing (make setup)` |
| `owner/a-dirty` | Detached HEAD, one untracked file | `(detached)`, `no upstream`, `1 changed` |

Capture the baseline from the current script with the variable unset and
confirm that it emits the four rows in the listed order. Use those captured
bytes for comparisons.

- **AC-1** (PRD-R1, PRD-R2, PRD-R3). Run status with the value `1`, both
  explicitly and with no command argument. Each run exits successfully with
  empty stderr. Stdout is exactly the concatenation of the baseline lines
  for `z-dirty`, `m-missing`, and `a-dirty`, in that order.
- **AC-2** (PRD-R1). Run status with the variable unset and with each of
  `''`, `0`, `true`, `01`, and `1 ` (trailing space). Each run exits
  successfully with empty stderr and all four baseline lines byte for byte.
- **AC-3** (PRD-R2). Use only the clean present entry in the manifest. With
  the value `1`, status exits successfully with empty stdout and stderr.
- **AC-4** (PRD-R4). For each named non-status command and one invalid command,
  compare unset and `1` runs from equivalent initial fixtures. Use disposable
  clones, a local Git remote and a deterministic `gh` stub. Compare stdout,
  stderr, exit code, and resulting repository and workspace state. Each pair
  matches. Review command dispatch and shared manifest handling to confirm
  that other values also leave those paths independent of the variable.

## Review

Reviewed v1 against the operator brief and `entries` and `cmd_status` in
`scripts/workspace.sh`. PRD-R1 through PRD-R4 each have a source and at least
one check. AC-1 through AC-4 each cite a defined requirement.

Verified the mixed fixture's baseline byte for byte against the current
script. AC-1 distinguishes unchanged output, upstream divergence treated as
a file change, a dropped missing row, and sorted or grouped output. Its byte
comparison catches reformatted lines. AC-2 distinguishes exact matching
from truthiness, numeric coercion and whitespace trimming. AC-3 catches an
extra summary or a failure when every row is omitted. AC-4 checks for the
filter spilling into other commands, including changes to side effects.
The proposed behavior remains hypothetical. No open decisions.
