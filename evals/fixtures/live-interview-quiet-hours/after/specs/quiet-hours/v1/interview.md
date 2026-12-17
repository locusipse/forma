# Interview

Shape: interview. Version: v1 (draft until Review says finished). Predecessor: none.
Source brief: operator statement in the run prompt ("The desktop notifier needs quiet hours..."). No project files existed (folder was empty; no spec).
The engineer could not answer live. Answers below are the engineer's pre-supplied answers, quoted or closely paraphrased. Anything marked Inference or Assumption is mine, not the engineer's.

## Source brief

| Decision ID | Question | Engineer’s answer or source | Remaining ambiguity |
|---|---|---|---|
| D1 | Who is affected, and what should they see during quiet hours? | "People who use the desktop notifier. During quiet hours no popup appears. Notifications that arrive are held and shown as one summary notification when quiet hours end." | Whether any notification bypasses this: see OQ1. Summary content beyond a count: OQ4. |
| D2 | How are quiet hours set? | "Two keys, start and end, as HH:MM local time in the file quiet.toml next to the notifier's other settings. One window for all applications." | Missing file: OQ3. Key names are `start` and `end` (from "two keys, start and end"). |
| D3 | Can the window cross midnight? | "Yes. 22:00 to 07:00 must work." | start equal to end: OQ5. Clock changes (DST): OQ6. |
| D4 | What happens when the settings are wrong? | "The notifier refuses to start and the message names the key that is wrong. It never guesses." | Exact list of "wrong" cases is an inference, see A2. |
| D5 | How will you know it works? | "With 22:00 to 07:00 and the clock at 23:30 a notification shows no popup. At 07:00 one summary appears that counts the held notifications." | Only the one example was given. |

## Questions and sourced answers

1. Who/what they see: answered, D1.
2. Configuration: answered, D2.
3. Midnight crossing: answered, D3.
4. Invalid settings: answered, D4.
5. Acceptance: answered, D5.
6. Which notifications should still get through (the brief says "there may be"; the engineer "has not thought about that yet"): NOT answered. Recorded as OQ1. D1 says "no popup appears" and "notifications that arrive are held", which, read literally, means no exceptions. I did not treat that as consent to have no exceptions; it stays open.

Assumptions (mine, to be confirmed):
- A1: Boundary handling: quiet at the start minute (22:00) and over; quiet ends at the end time (07:00), where D5 says the summary appears. Start inclusive and end exclusive is an inference from D5.
- A2: "Wrong settings" means: a key missing, a value not in HH:MM form, or hour/minute out of range (e.g. 25:00, 07:60). The engineer said only "wrong".
- A3: Held notifications are kept in memory while the notifier runs; persistence across restart is not specified (see OQ2).

## Open decisions

- OQ1: Should any notification bypass quiet hours (e.g. urgent or critical ones, or specific applications)? Engineer has not decided. Until answered the spec states no bypass behavior either way; PRD-R1 applies to every notification as the engineer's literal words say, and this is flagged as provisional.
- OQ2: If the notifier stops or restarts during quiet hours, are held notifications lost or restored? Does the summary appear if the notifier starts after the window ended?
- OQ3: If quiet.toml does not exist, does the notifier run with no quiet hours, or refuse to start?
- OQ4: What must the summary show besides the count (e.g. per-application counts, titles)? What if zero were held: is a summary shown? (Provisional: none, see A4 in spec.)
- OQ5: What does start equal to end mean (no quiet hours, always quiet, or invalid)?
- OQ6: Behavior when the local clock jumps (DST change, manual clock change) while in or near a window.
