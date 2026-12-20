---
name: gap-check
description: Use Forma Gap check to find what is missing or too loose in an existing architecture graph: it runs forma query gaps and judges three rubric findings, then proposes each as an edit to the graph's node folders.
---

# Gap check

Follow the shared [loop for changing a graph](../../references/graph-loop.md)
and write edits as [the graph format](../../references/graph-format.md)
describes. This skill reviews a graph that already exists. It finds holes and
returns each as an edit for the author to accept, correct or reject. It does not
add features nobody asked for.

Make the base first: the graph as it was handed in. Every edit this skill makes
is measured against it.

## Find the gaps

1. **Mechanical gaps.** Run `forma lint` (it must have no errors; if it has,
   report them and stop: a graph that does not lint cannot be checked), then
   `forma query gaps`. Keep its rows exactly as the program gave them, with
   their code, file (`<ID>/node.json`) and line, and give no row a different
   position. The query
   keeps a view in `.forma/` beside `graph/`; leave it out of any commit.
2. **Rubric findings.** Read the graph the way a builder would, node by node,
   and judge each against these three questions only:

   | Finding | A node has it when |
   |---|---|
   | `vague` | Someone with only this node and what it requires could not build it: its `intent` says nothing a test could fail, its exposed terms have no `takes`, `gives` or `promise`, or it names a job without saying what it does |
   | `too-much` | It holds several jobs that change for different reasons: it owns or exposes things that belong to unrelated parts, or its intent needs "and" to say what it is |
   | `needs-children` | It is one job, but the inside has parts that matter and a builder would have to decide them: an ordered set of steps, distinct strategies, or a piece with its own invariant. Being testable as written does not rule it out: an intent that lists several rules a builder must order or combine (a retry that waits, backs off, stops at a limit and then falls back) has this finding |

   Report a node under one finding. Do not report a node that is simply
   small, and do not report the same defect twice. Judge against the graph's
   own words, not against how you would have built it. Name at most the few
   nodes where a builder would be most likely to go wrong.

## Propose an edit for each gap

Apply each as an edit in place, so the engineer sees one diff. The graph's
Proposal records are for a diff kept for later; a gap check has no reason to
wait.

| Gap | The edit |
|---|---|
| `no-evals` | Add an `accept` entry (feature), an entry of `invariants` or a `promise` that the node's own `intent` and exposed terms support |
| `no-contract` | Add the `uses` entries of that `requires` that name what the requirer takes from the required node's `exposes` |
| `unexposed` | Correct the `uses` entry to a term the required node exposes, when exactly one fits; otherwise ask |
| `no-pattern` | Use the pattern a sibling of the same kind names, if there is one; otherwise ask. Never invent a pattern |
| `vague` | Sharpen the `intent` and contract where the graph already says enough; otherwise ask |
| `too-much` | Split the node into siblings (new node folders with the same `parent`) or move a job to the part that owns it, keeping the node and its ID and every other node's ID |
| `needs-children` | Add child nodes for the parts: new node folders whose `parent` is this node's ID, each with an `intent`; keep the parent's exposed edge as it was |

"Ask" means add a `question` record about the node (its `about` holds the
node's ID), with `options`, a `recommend` and an `undo` (see the loop), in
place of an edit that would make something up. A question is
an edit; it fills a gap with the author's decision still to come. Never
remove or rename an existing node, and do not change another node's meaning to
make an edit fit.

## Steps

1. Make the base, then `forma lint` and `forma query gaps`.
2. Judge the rubric and write down each finding and its edit.
3. Apply the edits, `forma fmt graph`, `forma lint` until no errors.
4. `forma impact --json . "$base"` and the text form for the report. Read
   `lostRules` in it: list each lost rule with the request that removes it (the
   gap or finding whose edit removes it), and restore one nobody asked to drop
   (put it back on the node that now holds the behaviour), before reporting;
   run `forma lint` and `forma impact` again after a restore. A `too-much` edit
   that moves what a node does to its children carries the rules with it.
5. Leave statuses alone. If the graph has records that look settled (an open
   question the graph now answers), say so in the report: only the engineer
   decides, and only `forma record` moves a status.

## Report

List every mechanical gap as the query gave it, then every rubric finding, each
with its edit in a line. Add these keys to the closing `json` block:

```json
{
  "skill": "gap-check",
  "base": "/tmp/base.x1",
  "lint": {"errors": 0, "warnings": 2},
  "mechanical": [
    {"code": "no-evals", "file": "SYS-.../node.json", "line": 1, "node": "cart", "edit": "Added an invariant ..."}
  ],
  "rubric": [
    {"finding": "vague", "node": "tic-tac-toe.scoreboard", "edit": "Sharpened the intent ..."}
  ],
  "impact": {},
  "lost": [
    {"kind": "invariant", "text": "Scores are right.", "node": "tic-tac-toe.scoreboard",
     "request": "The vague finding on scoreboard: its edit replaced the loose invariant with a count that only goes up."}
  ]
}
```

`mechanical` has one entry for every row of `forma query gaps` on the base
graph, with the row's code, file and line unchanged. `rubric` has one entry for
each finding. `node` is the dotted name. The value of `impact` is the whole
JSON object that `forma impact --json` printed, pasted as is and unchanged,
however long; a separate block or a pointer to it does not count. `lost` has one
entry for each rule left in the impact's `lostRules`, with the `request` that
removes it, and `[]` when none is.
