---
name: ingest
description: Use Forma Ingest when a person drops in prose about one system and wants a draft intent map, with every assumption listed as a question.
---

# Ingest

Follow the [intent map rules](../../references/intent-maps.md).

The person gives prose about one system: a description, notes, a README, or
the statements the Sort skill filed for it. Ingest drafts the system's
intent map once, for the person to review; everything downstream reads the
approved map, not the prose.

1. **Keep only intent.** Set aside every platform detail (language,
   framework, key binding, file format, transport) for the Target skill,
   and say which you set aside. A detail that cannot be told apart from
   intent is a question.
2. **Draft the boundaries.** Name the domains, their levels (lowest first),
   what each owns, what each exposes as operations with the terms they take
   and give, and the `uses` lines between them. Name the actors and the
   domain each enters. Name the shared terms and what each means. Start
   from [map.kdl](templates/map.kdl).
3. **Draft the features.** One feature per thing the system must do, in
   the one domain that owns it, with its intent, its needs, the operations
   it calls, the operations of its own domain it implements, and one plain
   sentence per rule. Put rules that hold for a
   domain's state as invariants, rules for several domains as policies, and
   measurable requirements as quality nodes with a measure and a limit.
   Leave ids off; `forma fmt` assigns them.
4. **List every assumption.** Each thing you chose that the prose did not
   say (a domain boundary, a level, a rule's wording, what counts as
   rejected) is a question in [questions.md](templates/questions.md), with
   the node it affects. Mark the map with `draft` until the person has
   answered them.
5. **Check it.** Run `forma fmt` and `forma validate` on the system's
   folder, and fix every error. Run `forma diagram` and show the person the
   domain graph and the feature graph with the questions.
6. **Look for leaks.** Dispatch the `leak-critic` agent on the map, and
   move each platform detail it finds to the target statements.

Remove `draft` only when the person approves the map and has answered or
deferred every question.
