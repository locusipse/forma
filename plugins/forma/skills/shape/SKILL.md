---
name: shape
description: Use Forma Shape when a person gives an example of a spec format, or describes one, and wants forma project to write specs in it.
---

# Shape

Follow the [intent map rules](../../references/intent-maps.md).

A spec shape is a folder: a manifest, `shape.kdl`, the Go templates it
names, and `prose.md`, which says what a model writes in each model slot.
`forma project --shape <folder>` writes specs in it. The shape holds no
content of its own.

1. **Read the example.** List the files the format has, and the sections
   of each.
2. **Choose the grain.** `unit` when the format describes one piece of
   work; `change` when it describes a delta, such as an added or removed
   requirement. A `change` shape may write one file per unit inside the
   change with `each="unit"` and `{unit}` in the path.
3. **Map every section to a slot.** Each slot is `binary`, filled by the
   program from its `from=` sources (`unit.path`, `unit.needs`,
   `unit.implements`, `unit.calls`, `unit.covers`, `unit.cases`,
   `unit.requirements`, `unit.invariants`, `unit.quality`, `target`,
   `system.terms`, `system.policies`), or `model`, prose the spec writer
   writes. Every shape has the five required slots: `scope`, `interfaces`,
   `rules`, `approach` and `checks`. `rules` and `checks` are always
   binary, so ids, cases and invariants are never retyped by a model. Put
   what the format has no place for in `overflow`.
4. **Write the folder.** Start from [shape.kdl](templates/shape.kdl) and
   [prose.md](templates/prose.md). Write one template per file, in Go's
   `text/template`, placing each slot with `{{slot "<name>"}}` and opening
   with `{{.Banner}}`. Describe each model slot in `prose.md` under a
   `## <slot>` heading: what to write, how long, and what never to write.
5. **Check it.** Run `forma project` on a system with a fresh partition
   and `--shape <the folder>`. The program rejects a manifest that lacks a
   required slot, makes `rules` or `checks` a model slot, names an unknown
   source, or leaves a slot unplaced. Show the person one unit's files
   next to the example.

Bump the shape's `version` whenever its slots or templates change.
