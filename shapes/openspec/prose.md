# OpenSpec: the prose a model writes

The spec writer writes these slots once for the whole change, from the
prompt bundle `forma project` writes. The requirements, scenarios,
invariants and interfaces are copied in by the program.

## why

Two to four sentences on why this change is made: what the system gains,
in the words of the intent map. Name no language, library or file.

## approach

How the change is built on the target: the structure of each unit's code
inside its path, the data each keeps, and how each honours the interfaces
it implements or calls, within the target's language, runtime and
constraints. Cite requirement ids where a choice serves one. Introduce no
behaviour beyond the requirements.

## steps

A numbered checklist of tasks in the order of the units, `- [ ] 1.1 ...`,
each small enough to verify alone and naming the requirement ids it makes
pass. The last task runs every check under "Checks".
