# Spec

- Shape: spec-kit; version v1; status **draft** (open questions below)
- Source brief: operator statement in the run request (feature paragraph). Principles: `constitution.md`.

## User scenarios

| Requirement ID | User scenario | Acceptance check |
|---|---|---|
| PRD-R1 | A maintainer runs `changelog add "Fix typo"`; the entry appears as the last entry under `## Unreleased`, after entries already there, before the next section. | AC1 |
| PRD-R2 | A maintainer in a folder with no `CHANGELOG.md` runs the command and gets a new file with the `## Unreleased` heading first and the entry under it. | AC2 |
| PRD-R3 | A maintainer runs `changelog add ""`; they see a message on standard error, status is 1, and the file is not touched (nor created). | AC3a, AC3b |
| PRD-R4 | A maintainer who has hand-edited the changelog (spacing, other sections) finds every line other than the new one unchanged. | AC4 |
| PRD-R5 | Running the command offline, repeatedly, from the same starting file always yields identical bytes with no date, time or random value. | AC5a, AC5b |

## Requirements and acceptance

### Requirements

- **PRD-R1** `changelog add TEXT` (TEXT non-empty) appends the line `- TEXT` under the `## Unreleased` heading of `CHANGELOG.md` in the current folder, after the entries already under that heading. Source: brief. Principles: P2.
- **PRD-R2** If `CHANGELOG.md` does not exist in the current folder, it is created containing the `## Unreleased` heading first, followed by the entry line. Source: brief. Provisional byte layout: A1 / Q2.
- **PRD-R3** If TEXT is empty, the command prints a message to standard error, exits with status 1, and does not touch the file: an existing file keeps its bytes and modification, and a missing file stays missing. Source: brief.
- **PRD-R4** Every line of the file other than the added entry (and, for a new file, the heading) is byte for byte as before. Source: brief. Principles: P2.
- **PRD-R5** The command works offline and writes nothing derived from time, randomness or environment; the result depends only on the starting file and TEXT. Source: brief principles P1, P3.

### Assumptions (not in the brief; revisit if answered otherwise)

- **A1** A newly created file is exactly `## Unreleased\n\n- TEXT\n` (blank line after heading, final newline).
- **A2** "After the entries already there" means after the last non-blank line of the `## Unreleased` section, so blank lines separating it from the next heading stay after the new entry.
- **A3** A successful run exits with status 0 and the file is the only effect.
- **A4** The heading is matched as a whole line equal to `## Unreleased`.
- **A5** The new line ends with `\n`. TEXT is used exactly as given (no trimming, escaping or capitalisation).

### Acceptance checks

Run each in a fresh empty temporary folder; the command under test is `changelog`.

- **AC1** (PRD-R1, R4) Starting file:
  `# Changelog\n\n## Unreleased\n\n- b\n- a\n\n## 1.0.0\n\n- old\n`. Run `changelog add c`. Expected file:
  `# Changelog\n\n## Unreleased\n\n- b\n- a\n- c\n\n## 1.0.0\n\n- old\n`, status 0. The entries `b`, `a` are deliberately unsorted, so sorting fails; the following section means appending at end of file fails; inserting at the top of the section fails.
- **AC2** (PRD-R2) No `CHANGELOG.md`. Run `changelog add first`. File equals `## Unreleased\n\n- first\n` (provisional layout, A1), status 0. Checks heading-first and creation.
- **AC3a** (PRD-R3) Starting file as in AC1. Run `changelog add ""`. Status is 1, standard error is non-empty, standard output is empty, file bytes (and modification time) identical to the start. An implementation that appends `- ` or rewrites the file fails.
- **AC3b** (PRD-R3) No `CHANGELOG.md`. Run `changelog add ""`. Status 1, non-empty standard error, and `CHANGELOG.md` still does not exist. An implementation that creates the heading before validating fails.
- **AC4** (PRD-R4) Starting file:
  `# Changelog  \n\nintro\ttext\n\n## Unreleased\n- x\n\n\n## 0.9\n- y  \n\n\n`. Run `changelog add z`. Expected: `# Changelog  \n\nintro\ttext\n\n## Unreleased\n- x\n- z\n\n\n## 0.9\n- y  \n\n\n`. Trailing spaces, tabs, repeated blank lines and the missing blank after the heading survive; a normalising rewriter fails.
- **AC5a** (PRD-R5) Two separate temporary folders with the same AC1 starting file; run `changelog add c` in each. The two resulting files are byte-identical (`cmp`), and contain no date, time or random token that is not in the starting file or TEXT. Repeat with a pause of at least one second between the runs.
- **AC5b** (PRD-R5) Run AC1 and AC2 with networking disabled (or in a sandbox without network); results unchanged.

### Out of scope

Release cutting, removing or editing entries, other subcommands, categories, sorting, deduplication, reading other folders or other file names.

### Open questions (unanswered; nobody could be asked in this run)

- **Q1** Does P3 ("running the same command twice on the same file gives the same bytes") mean determinism (this spec) or idempotence (a second identical `add` must not change the file)? It changes the result of running `changelog add c` twice: two `- c` lines versus one. AC checks do not cover a second run on the same file until this is answered.
- **Q2** Exact layout of a new file: blank line between heading and first entry, and the final newline (A1).
- **Q3** What happens when `CHANGELOG.md` exists but has no `## Unreleased` heading? Options: add the heading (where: top, or after a title line), or fail. Not specified; no check written.
- **Q4** Is TEXT with leading/trailing whitespace, whitespace-only, or containing a newline "empty" or valid? Is more than one argument joined or rejected? No check written.
- **Q5** Placement relative to blank lines and non-list content inside the section (A2), and an `## Unreleased` section that is the last in a file without a trailing newline.
- **Q6** CRLF files: keep CRLF for the new line? (PRD-R4 requires existing lines to stay unchanged.)
- **Q7** Is any success output on standard output wanted, and is status 0 correct (A3)? What status and message when the file cannot be written?
- **Q8** Heading match tolerance: trailing spaces, `## unreleased`, `## Unreleased` in a code fence, duplicate headings (A4).
