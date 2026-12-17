# Spec: `--quiet` flag for `backup`

Shape: lightweight. Version: v1. Status: finished draft with open questions (see Open questions). Predecessor: none.
Source: operator brief (engineer's statement, "Add a `--quiet` flag to the `backup` command…", this run). No code exists in the project folder or in the base-made folder, so current behavior is not observed; "today's output" is defined only as "whatever `backup` prints without the flag".

## Outcome and scope

`backup --quiet` prints nothing to standard output when the run succeeds. Errors still go to standard error and the exit status is unchanged. Without the flag, output is exactly as today. The flag has only the long form; `-q` is not added.

Out of scope: other commands, any change to what is printed without the flag, a short form, log files.

| Requirement ID | Source | Acceptance check ID and action | Expected result |
|---|---|---|---|
| PRD-R1 | Brief: "With it, a successful run prints nothing to standard output" | PRD-C1: run `backup --quiet` on a setup where plain `backup` succeeds and prints something to stdout; capture stdout | stdout is empty (0 bytes); exit status 0 |
| PRD-R2 | Brief: "Errors still go to standard error and the exit status does not change" | PRD-C2: run `backup --quiet` on a setup where plain `backup` fails (e.g. missing source); capture stdout, stderr, status | stderr and exit status identical to plain `backup` on the same setup; stdout is empty or identical to plain `backup` (see OQ-2) |
| PRD-R3 | Brief: "Without the flag the output is what it is today" | PRD-C3: run plain `backup` on the same successful setup as PRD-C1 before and after the change | stdout, stderr and exit status byte-identical to the pre-change run |
| PRD-R4 | Brief: "There is no short form: `-q` is not wanted" | PRD-C4: run `backup -q` | `-q` is not accepted as quiet: the command reports an unknown/invalid option the same way it does for any other unknown option, and prints no backup output as a quiet run would; help text does not list `-q` |

## Requirements

- PRD-R1: With `--quiet`, a successful `backup` writes nothing to stdout.
- PRD-R2: With `--quiet`, failures still write their error messages to stderr, and the exit status equals the one without the flag.
- PRD-R3: Without `--quiet`, `backup` behaves exactly as before.
- PRD-R4: Only `--quiet` is recognized; `-q` is not defined.

## Acceptance checks

- PRD-C1 (PRD-R1): Use a fixture where plain `backup` succeeds and visibly prints to stdout. Run with `--quiet`; assert stdout is 0 bytes and status is 0. The fixture must produce non-empty stdout without the flag, otherwise the check passes vacuously. A wrong implementation that redirects stderr too, or that exits early without backing up, is caught by also asserting the backup artifact exists and equals that of the plain run.
- PRD-C2 (PRD-R2): Use a fixture where plain `backup` fails with a stderr message and nonzero status. Compare stderr and status for `--quiet` against plain. A wrong implementation that swallows stderr or forces status 0 fails.
- PRD-C3 (PRD-R3): Capture plain-run stdout, stderr and status before the change and compare after. A wrong implementation that makes quiet the default fails.
- PRD-C4 (PRD-R4): Run `backup -q` and `backup --help`. A wrong implementation that adds `-q` as an alias fails: `-q` would produce empty stdout and succeed.

## Open questions

- OQ-1: What does `backup` print today, and where (stdout vs stderr)? Not observable here because no code is present. Affects PRD-C1/C3 fixtures; any progress or warning text currently on stderr on a successful run is assumed to stay on stderr under `--quiet` (assumption, unconfirmed).
- OQ-2: On a failing run with `--quiet`, may partial stdout (progress lines printed before the error) still appear, or must stdout be empty? The brief only says a *successful* run prints nothing. Affects PRD-C2's stdout expectation.
- OQ-3: Does a run that succeeds with warnings count as "successful" for silence purposes?
- OQ-4: Exact behavior and message for an unknown option (PRD-C4) depends on the project's argument parser, unknown until code is available.
- OQ-5: Should `--quiet` be mentioned in the `backup` help text? Assumed yes (not stated in the brief).

## Review

Reviewed version: v1. Walked each requirement (PRD-R1..R4) to the brief and to a check (PRD-C1..C4), and each check back to a requirement; all IDs resolve and are defined once. Each check was tried against a plausible wrong implementation (see Acceptance checks). No independent or operator review occurred. Remaining weakness: expected results for PRD-C2 and PRD-C4 depend on OQ-2 and OQ-4, and fixtures depend on OQ-1, since no code was available to inspect. The spec is complete as far as the brief allows; the open questions are recorded unanswered.
