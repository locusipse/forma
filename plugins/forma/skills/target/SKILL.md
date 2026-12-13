---
name: target
description: Use Forma Target when a person says what platform one system should be built on, to draft its target profile and flag the systems it requires.
---

# Target

Follow the [intent map rules](../../references/intent-maps.md).

The person gives the platform wanted for one system whose map exists:
language, runtime, constraints, where the code lives, and any platform
details the Sort, Draft Map and Ingest skills set aside. Target drafts one profile,
`targets/<name>.kdl`, starting from [target.kdl](templates/target.kdl).

1. **Place every domain.** Give each domain of the map, and the shared
   terms, a folder. `forma validate` rejects a domain the target does not
   place. For a system split across processes, write a `unit` per process
   with its language and its domains, and a `crossing` with a transport for
   every `uses` line that crosses units.
2. **Bind every resource.** Each resource in the map gets a `bind` line
   saying what it is on this platform.
3. **Add platform features.** A feature that only makes sense here (typing
   a cell number, clicking a cell) goes in the target, in a domain the map
   already declares, calling only operations the map exposes. If it needs
   more, the fix belongs in the map: say so, and stop.
4. **Flag required systems.** Every other system this one is built against
   is a `requires` line, with a version. Flag each to the person: the atlas
   must declare it, and the Sort skill changes the atlas, not this one.
5. **Check it.** Run `forma validate` and `forma check` against the code
   if any exists, and show the person the findings.

Nothing in the profile changes what the system does. If a statement would,
it is intent: return it to the map with the person's approval.
