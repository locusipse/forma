# Quiet hours interview

Interview v1. Source S1 is the engineer's brief and answers in this session. No predecessor.

## Source brief

| Decision ID | Question | Engineer's answer or source | Remaining ambiguity |
|---|---|---|---|
| D-1 | Who is affected and what do they see? | Quoted: people who use the desktop notifier; no popup in quiet hours; held notifications shown as one summary when quiet hours end | None |
| D-2 | How are quiet hours set? | Quoted: start and end as HH:MM local time in `quiet.toml`; one window for all applications | None |
| D-3 | Can the window cross midnight? | Quoted: yes, 22:00 to 07:00 must work | None |
| D-4 | What happens when the settings are wrong? | Quoted: the notifier refuses to start and the message names the wrong key | None |
| D-5 | How will it be known to work? | Quoted: at 23:30 with 22:00 to 07:00 no popup; at 07:00 one summary that counts the held notifications | None |
| D-6 | Do urgent notifications bypass quiet hours? | Not answered; the brief says the engineer has not thought about it | Whether anything bypasses quiet hours |

## Questions and sourced answers

D-1 to D-5 are quoted from the engineer, one question at a time. Nothing in them is inferred, except that "held" means kept until quiet hours end. D-6 was asked and not answered, so it is not decided here.

## Open decisions

- D-6 Whether urgent notifications bypass quiet hours. No requirement depends on it; the spec holds every notification during quiet hours until the engineer decides.
