# Spec Kit: the prose a model writes

The spec writer writes these slots for one unit at a time, from the prompt
bundle `forma project` writes. Everything else in the spec is copied in by
the program and is never retyped.

## summary

Two to four sentences on what this unit delivers and why, in the words of
the intent map. Name no language, library or file: the summary is the same
for every target.

## approach

How to build this unit on the target: the structure of the code inside the
unit's path, the data it keeps, and how it honours each interface it
implements or calls, within the target's language, runtime and
constraints. Cite rule ids where a choice serves one. Introduce no
behaviour beyond the rules, and reach no domain the unit does not call.

## steps

An ordered list of tasks that build the unit, each small enough to verify
alone. Each task names the rule ids or checks it makes pass. The last task
runs every check listed under "Checks that end the work".
