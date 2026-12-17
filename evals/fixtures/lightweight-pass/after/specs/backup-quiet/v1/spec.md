# Quiet backup

Forma Lightweight · v1 · Finished · No predecessor

## Outcome and scope

`backup --quiet` prints nothing to standard output when the backup succeeds. Errors still go to standard error and the exit status does not change. Without the flag nothing changes. A short form is outside the change. The source is S1, the operator's brief.

| Requirement ID | Source | Acceptance check ID and action | Expected result |
|---|---|---|---|
| PRD-R1 | S1, the flag | TEST-1 Run `backup --quiet` on a healthy source | Standard output is empty and the exit status is 0 |
| PRD-R2 | S1, errors and status | TEST-2 Run `backup --quiet` with a source folder that does not exist | The error text is on standard error, standard output is empty, and the status equals that of the same run without the flag |
| PRD-R3 | S1, unchanged output | TEST-3 Run `backup` without the flag on a healthy source | Standard output is byte for byte what the command printed before the change |
| PRD-R4 | S1, no short form | TEST-4 Run `backup -q` | The command rejects `-q` as an unknown option, as before |

## Requirements

- **PRD-R1** With `--quiet`, a successful run writes nothing to standard output (TEST-1).
- **PRD-R2** With `--quiet`, a failing run reports on standard error and exits as it did without the flag (TEST-2).
- **PRD-R3** Without `--quiet`, output is unchanged (TEST-3).
- **PRD-R4** `-q` is not added (TEST-4).

## Acceptance checks

- **TEST-1** (PRD-R1) Seed a small source, run `backup --quiet`, require exit 0 and compare the captured standard output with the empty string.
- **TEST-2** (PRD-R2) Run with a missing source twice, with and without `--quiet`. Both exit with the same status and write the same standard error.
- **TEST-3** (PRD-R3) Capture the output of the old command on the same source and compare byte for byte.
- **TEST-4** (PRD-R4) Run `backup -q` and require the same refusal as any unknown option.

## Review

Reviewed v1 against the brief. Each requirement has a source and one check, and each check cites a requirement. TEST-1 fails an implementation that still prints a summary line. TEST-2 fails one that hides errors. TEST-3 fails one that changes the default output. TEST-4 fails one that adds the short form. No open questions.
