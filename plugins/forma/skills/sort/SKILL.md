---
name: sort
description: Use Forma Sort first when a person brain-dumps a whole project, mixing what to build with stack, topology and parts, to file each statement and draft the atlas before any map.
---

# Sort

Follow the [intent map rules](../../references/intent-maps.md).

Sort runs before any map on anything larger than one system. A brain dump
mixes intent with prescriptions about stack and topology; Sort separates
them, so that what the system does goes to a map, how it is built goes to a
target, and which parts exist goes to the atlas.

1. **File every statement.** Dispatch the `sorter` agent with the brain dump
   and the project's folder. It files each statement as intent, target,
   policy, atlas or question, and proposes the parts. Do not file
   statements yourself in the same step: the person reviews the agent's
   filing as written.
2. **Ask the one question for each part.** For every part the sorter
   proposes, ask the person whether it is a separate thing with its own
   features, built and changed independently (its own system), or one thing
   deployed in pieces (one system whose target splits its domains). Do not
   answer it for them.
3. **Let the person move things.** Parts may merge or split, and features
   may move between systems. Record each move in the filing.
4. **Write the atlas.** Write `atlas.kdl` from the answers, starting from
   [atlas.kdl](templates/atlas.kdl), with an `at=` folder for each system
   and a `requires` line for each dependency the person confirmed. The
   atlas holds topology only: no terms, rules or interfaces. Run `forma
   validate` at the project's root.
5. **Hand each system on.** Give each system's filed intent statements to
   the Ingest skill (or, where they are thin, draft the map with the
   Draft Map skill), and its target statements to the Target skill, one
   system at a time. Keep the filing, from
   [sorting.md](templates/sorting.md), beside the atlas until every system
   has an approved map.

Every question stays open until the person answers it; never turn one into
a node.
