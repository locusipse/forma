# Quiet hours spec

## Requirements and decision references

| Requirement ID | Decision ID | Acceptance check and expected result |
|---|---|---|
| PRD-R1 | D-1 | Inside the window a notification shows no popup; it is held. Expected: no popup appears and the held count rises by one |
| PRD-R2 | D-1 | When quiet hours end one summary notification appears that counts the held notifications. Expected: at 07:00 exactly one summary reads the held count |
| PRD-R3 | D-2, D-3 | The window is read from `start` and `end` in `quiet.toml`, as local HH:MM, and may cross midnight. Expected: with 22:00 and 07:00 the times 23:30 and 03:00 are inside and 12:00 is outside |
| PRD-R4 | D-4 | A wrong or missing key stops the notifier at start and the message names the key. Expected: `start = "25:00"` exits non-zero with a message naming `start`, and no notification is processed |

## Acceptance checks

With 22:00 to 07:00 and the clock at 23:30, send three notifications: no popup. At 07:00: one summary that says three. These are the engineer's own check (D-5) and cover PRD-R1 and PRD-R2.

## Review

Interview v1 reviewed against interview.md. Each requirement cites a decision the engineer answered and has a check with its expected result. The engineer's answers are kept as quoted. D-6 stays open and is not answered here.
