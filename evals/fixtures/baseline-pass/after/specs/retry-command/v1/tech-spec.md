# Tech Spec

## Design sections and requirement citations

| Design ID | Requirement IDs | Design decision | Failure behavior |
|---|---|---|---|
| TS-1 | PRD-R1, PRD-R3 | A loop runs the command up to N times, keeps the status of the latest run and ends at the first status 0 | After the last failure retry exits with the kept status |
| TS-2 | PRD-R2, PRD-R5 | Before each run retry writes the attempt line to standard error, then runs the command with the streams inherited | A command that cannot start counts as an attempt with its shell status |
| TS-3 | PRD-R4 | The count is checked against a digits-only, non-zero pattern before the loop | A bad count writes the usage line, exits 2 and starts no command |
