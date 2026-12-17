# Spec: quiet hours for the desktop notifier

Shape: interview. Version: v1 (draft; open questions remain). Predecessor: none.
Source: [interview.md](interview.md) (decisions D1–D5, open questions OQ1–OQ6).

## Requirements and decision references

| Requirement ID | Decision ID | Acceptance check and expected result |
|---|---|---|
| PRD-R1 | D1 | C1, C2: during quiet hours a notification produces no popup and is held. Provisional pending OQ1 (no exceptions defined). |
| PRD-R2 | D1, D5 | C1, C3: when quiet hours end, exactly one summary notification is shown, and it states the number of held notifications. |
| PRD-R3 | D2 | C4: start and end are read as HH:MM local time from `start` and `end` in `quiet.toml`, located next to the notifier's other settings. |
| PRD-R4 | D2 | C5: the one window applies to notifications from every application. |
| PRD-R5 | D3 | C1, C6: a window whose start is later than its end (22:00 to 07:00) covers the time from start to midnight and from midnight to end. |
| PRD-R6 | D4 | C7, C8, C9: if `start` or `end` is wrong, the notifier does not start and its message names the wrong key. |
| PRD-R7 | D4 | C7, C8, C9: the notifier never substitutes a default or corrected value for a wrong setting. |
| PRD-R8 | D1 | C10: outside quiet hours notifications show a popup as before, and nothing is held. (Inference from D1: the engineer restricts the change to quiet hours.) |

Assumptions used by the checks: A1 (start inclusive, end exclusive), A2 (wrong = missing, not HH:MM, out of range), A4 (zero held at the end: no summary; provisional, OQ4). See interview.md.

## Acceptance checks

Use a controllable clock.

- C1 (PRD-R1, R2, R5; the engineer's example D5): quiet.toml `start = "22:00"`, `end = "07:00"`. Clock 23:30: send 3 notifications. Expect no popup. Advance to 07:00: expect exactly one summary notification whose text contains the count 3. Using 3 (not 1) fails an implementation that shows each held item or hardcodes a count.
- C2 (PRD-R1): same settings, clock 02:00 (after midnight, inside the window). Send a notification. Expect no popup. Fails an implementation that treats the window as start<=t<end only.
- C3 (PRD-R2): after C1, expect no second summary at 07:01 or later, and exactly one summary total. Fails an implementation that repeats or emits one per notification.
- C4 (PRD-R3): set `start = "21:15"`, `end = "06:45"`. Expect quiet at 21:15 and at 06:44, popups at 21:14 and 06:45 (A1). Fails an implementation that ignores minutes or the file values.
- C5 (PRD-R4): during the window send notifications from two different applications. Expect no popup for either, and both counted in the one summary (count 2).
- C6 (PRD-R5): window `start = "07:00"`, `end = "22:00"` (not crossing midnight): at 12:00 quiet, at 23:30 popup. Fails an implementation that always treats start>end logic.
- C7 (PRD-R6, R7): `start = "25:00"`. Expect the notifier to refuse to start, with a message containing `start`. Expect no running notifier.
- C8 (PRD-R6, R7): `end = "7am"`. Expect refusal and a message containing `end`, not `start`. Fails an implementation that reports the wrong key or a generic message.
- C9 (PRD-R6, R7): `end` key missing. Expect refusal, message naming `end`. Fails an implementation that defaults it.
- C10 (PRD-R8): same settings as C1, clock 12:00. Expect a popup, with nothing held and no summary at any later time.

## Open questions (not answered; not decided by this spec)

OQ1 notifications that must bypass quiet hours; OQ2 restart behavior and late start; OQ3 missing quiet.toml; OQ4 summary content beyond count, and zero-held case; OQ5 start equal to end; OQ6 clock changes. Full text in interview.md. No requirement or check above covers them.

## Review

Version reviewed: v1. Status: DRAFT, not finished, because OQ1 (the engineer's own flagged concern) and OQ2–OQ6 have no engineer answer.
- Walk forward: PRD-R1..R8 each have a source decision and at least one check. Walk back: C1..C10 each trace to a requirement. All cited IDs are defined in this version.
- Preservation: D1–D5 are carried as the engineer stated. Inferences (A1, A2, A4, PRD-R8) are labeled as such and not attributed to the engineer.
- No consent invented: PRD-R1 is marked provisional; it does not claim the engineer decided there are no exceptions.
- Wrong-implementation check: each check names a plausible failure it catches (see each check).
- Independent or operator review: none occurred.
