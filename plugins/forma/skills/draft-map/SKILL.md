---
name: draft-map
description: Use Forma Draft Map when a person wants an intent map for one system drafted by answering questions, one area at a time, instead of writing prose first.
---

# Draft Map

Follow the [intent map rules](../../references/intent-maps.md).

The person answers questions about one system; the answers, not your
guesses, become its intent map. This is the Ingest skill with
the questions asked first: Ingest drafts from prose and lists what it
assumed, Draft Map asks before it assumes. For a whole project, run Sort
first and draft each of its systems here.

1. **Ask in order.** Work through [the questions](templates/questions.md)
   one area at a time: what the system is for and who uses it, the terms,
   the domains and their levels, what each domain owns and exposes, the
   features and their rules, the policies and quality limits. Ask a few
   questions at a time and wait for the answers; offer a likely answer the
   person can accept or change.
2. **Keep only intent.** When an answer names a platform detail (language,
   framework, key, screen, file format, transport), set it aside for the
   Target skill and say so. Ask whether the same rule would hold on a web
   page, in a terminal and as a library; if not, it belongs to a target.
3. **Write as you go.** After each area, write that part of the map from
   the [map.kdl](templates/map.kdl) template, show it, and
   run `forma fmt` and `forma validate` on the system's folder. Fix every
   error before the next area. Leave ids off; `forma fmt` assigns them.
4. **Record what is not answered.** A question the person defers, or an
   answer you had to interpret, goes in [open-questions.md](templates/open-questions.md), with
   the node it affects. Keep `draft` at the top of the map while any is open.
5. **Check it.** Run `forma diagram` and show the domain graph and the
   feature graph. Dispatch the `leak-critic` agent on the map, and take each
   finding back to the person as a question.

Remove `draft` only when the person approves the map and has answered or
deferred every question. Save or commit nothing without their approval.
