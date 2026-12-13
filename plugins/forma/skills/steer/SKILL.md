---
name: steer
description: Use Forma Steer when a person wants something new in a system or corrects a generated spec, to route each change to the layer that owns it and show its impact before approval.
---

# Steer

Follow the [intent map rules](../../references/intent-maps.md).

Each system has one living map. A new feature, a note on a node, or a fix
made to a generated spec is a proposed change to the layer that owns it,
never an edit to the generated file and never a second map.

1. **Route it.** Decide which layer owns the change with the routing table
   in the rules: atlas, intent map, target profile, or cached prose. A
   platform detail never lands in the map. If the change mixes layers,
   split it and route each part.
2. **Draft the change as a diff.** Edit the source in a working copy, not
   in place: usually one new feature in one domain, with its intent, rules
   and needs. Run `forma fmt` and `forma validate` on the copy.
3. **Show the impact.** Run `forma diff --from <the current map>` on the
   copy and `forma status` after a partition of it. Write the report with
   [change.md](templates/change.md): which units are new, which specs go
   stale, the version bump, and whether it touches anything frozen or adds
   a `uses` line. A change that fits inside existing interfaces only adds
   units; one that needs a new operation or `uses` line spreads to every
   unit that depends on it. Say which.
4. **Ask for approval.** Show the person the diff and the report. Apply
   nothing they have not approved.
5. **Apply and regenerate.** Apply the change to the source, run
   `forma partition` and `forma project` for the units the report named,
   and show that the regenerated file now says what the person wanted.
   For a wording fix, write the prose cache file with the input hash the
   prompt bundle gives, and project again.

When the fix was made to a generated file, compare the regenerated file
with the person's fix line by line and list any difference.
