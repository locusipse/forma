# Tech Spec

Shape: baseline. Version: v1 (DRAFT). Source: brief, and prd.md v1 in this directory.
Assumption: `retry` is one POSIX `sh` script, `bin/retry`, with no dependencies beyond `sh`. The brief does not name a language (it says "a shell command"); this is the builder's baseline choice.

## Design sections and requirement citations

| Design ID | Requirement IDs | Design decision | Failure behavior |
|---|---|---|---|
| TS-1 | PRD-R4, PRD-R6 | Validate before anything runs. Require at least 2 arguments. Require the first to match the whole pattern of digits only, with a value above zero (use `case` on the string, e.g. reject `''`, `*[!0-9]*`, and all-zero strings). Validation never runs the command. | On failure, write one line `usage: retry COUNT COMMAND [ARG...]` to standard error, exit 2. Nothing is written to standard output. Handling of `+3`, `03` and huge values is open (OQ-2). |
| TS-2 | PRD-R1, PRD-R2 | Shift the count off. Loop K from 1 to N. Before each run, `printf 'attempt %s of %s\n' K N >&2`. Run `"$@"` so the arguments are not re-split. Stop the loop on status 0. No sleep. | If the command is not found or not executable, the shell's status (127 or 126) counts as that attempt's failure and the loop continues. |
| TS-3 | PRD-R5 | Do not redirect, capture or filter the command's streams. It inherits standard output, standard error and standard input directly. `retry` writes only the attempt lines, and only to standard error. | Standard input after attempt 1 is not specified (OQ-4). |
| TS-4 | PRD-R1, PRD-R3 | Keep the last status in a variable (`rc=$?`). Exit 0 on the first success, else exit with `rc` after the Nth failure. | A signal-killed command gives the shell's 128+signal status, passed through as is. |

Not designed: delay between attempts (out of scope in the brief).
