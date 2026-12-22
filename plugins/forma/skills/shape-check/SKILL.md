---
name: shape-check
description: Use Forma Shape check to review the shape of a whole architecture graph without reading code: it reports the rows of forma query shape and judged findings, each with a Steer request, and edits nothing.
---

# Shape check

Follow the shared [loop for changing a graph](../../references/graph-loop.md)
for how to find the graph and write the report, and read the files as
[the graph format](../../references/graph-format.md) describes. Shape check is the one graph
skill that edits nothing. It reads the graph as a whole, the way a reviewer
reads a design, and returns a report. Fixing a finding is a separate change, and
the author decides which: each finding comes with a request to give Steer. A
restructuring of the whole graph is too large to approve as one diff.

There is no base: nothing is edited, so there is nothing to compare. Do not run
`forma fmt` (it would mint IDs and rename folders), `forma impact` (there is no base to
measure against) or `forma record` (no status moves). Leave every file of
`graph/` as it was, byte for byte. The query keeps a view in `.forma/` beside
`graph/`; leave it out of any commit.

It stops on no question, so [questions.json](questions.json) declares none.

## The rows

1. `forma lint` must have no errors. If it has, report them and stop: a graph
   that does not lint cannot be checked.
2. Run `forma query shape`. Keep its rows exactly as the program gave them, in
   its order and with their code, file, line, column and message, and give no
   row a different position. Do not add, drop or reword one.

| Row | The program says it when |
|---|---|
| `orphan` | An architecture node is required by nothing, so no feature lands on it |
| `unlanded` | A feature requires nothing, so it lands on nothing |
| `cross-system` | A node requires a part of another system instead of that system's exposed edge |
| `hub` | A node is required by more than 5 architecture nodes |

## Count the systems

Before judging, count what each system holds. A system is a node of kind
`system`; its components are the `service`, `library`, `data-model` and
`command-line` nodes whose dotted name starts with its name, and its features
are the `feature` nodes whose dotted name starts with its name. `outside` nodes
and the system nodes themselves are not counted. Take the counts from
`forma query status` (it lists every node with its kind and dotted name) or
from the `node.json` manifests, one line per system, and write them in the report as
`systems`, before any finding. Judge `lopsided` from these counts, not from a
feeling for the files' lengths.

A system that holds most of the graph's components while the others hold one or
none is `lopsided`, and a report that leaves it out is wrong. Say it plainly:
one system with ten of twelve components and all the features, next to systems
with one component each, is `lopsided`, and must be reported.

## The findings

Read the graph the way a builder who knows only the graph would, and judge it
against these four questions only. Judge against the graph's own words, not
against how you would have built it, and do not read code.

| Finding | The graph has it when |
|---|---|
| `layering` | A dependency runs against the layers the systems' intents state: an `intent` says what may depend on what (the rules never on the screen, storage below the services), and a `requires` runs the other way |
| `duplicate` | Two nodes have the same job: their intents, `owns` and exposed terms say the same thing under two names |
| `misplaced` | A node sits in a system whose intent it does not serve: its job belongs to another system, or to a node of its own |
| `lopsided` | One system holds most of the graph's components and the features that land on them, while the others hold one or none: read it from the counts of `systems` |

Report a defect under one finding, and the same defect once. Do not report a
node that is simply small. A mechanical row is not a finding too: an orphan or a
cross-system row stays a row. Report at most the few findings a builder would be
most likely to go wrong on.

For each finding give the dotted names of the nodes it is about, a line on why
(quoting the intent or the edge that shows it), and a request the author can
give Steer as it stands: one change, in the words the author would use, naming
the nodes. "Move `notices` into `lending`, where its intent says it belongs" is
a request. "Fix the layering" is not. Write the request even where the finding
is a judgement the author may reject.

## Steps

1. `forma lint`, then `forma query shape`.
2. Count each system's components and features.
3. Read the graph and judge the four findings, `lopsided` from the counts.
4. Write the report and stop. Change no file of `graph/`.

## Report

Write the rows first, as the program gave them, then the counts of each system,
then the findings. Add these
keys to the report's closing `json` block, with `base` null:

```json
{
  "skill": "shape-check",
  "base": null,
  "lint": {"errors": 0, "warnings": 3},
  "rows": [
    {"file": "SVC-.../node.json", "line": 1, "col": 1, "code": "cross-system", "message": "..."}
  ],
  "systems": [
    {"system": "lending", "components": 4, "features": 2},
    {"system": "notices", "components": 1, "features": 0}
  ],
  "findings": [
    {
      "finding": "misplaced",
      "nodes": ["lending.notices"],
      "why": "Its intent is to print labels, which no part of lending's intent covers.",
      "request": "Move the notices library out of lending into its own system, and keep what requires it."
    }
  ]
}
```

`rows` is the `shape` list of `forma query shape`, unchanged. `systems` has one
entry for each system of the graph, with the number of its components and of its
features. Each finding is
one of `layering`, `duplicate`, `misplaced` and `lopsided`, with its `nodes`,
its `why` and its `request`. To make a change, the author gives a request to
`/forma:steer`.
