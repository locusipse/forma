---
name: capture
description: Use Forma Capture to turn a saved run or code worth keeping into a drafted decision, data model or signature in the architecture graph, or a pattern folder you name, each carrying from.
---

# Capture

Follow the shared [loop for changing a graph](../../references/graph-loop.md)
and write edits as [the graph format](../../references/graph-format.md)
describes. The loop of generating, reviewing, capturing and generating again
only improves the next run if what a run or a piece of code taught is written
down. This skill drafts that, as one diff, for the author to accept, correct or
reject. It never commits.

Make the base first: the graph as it was handed in.

## What is captured

The author names the source: a saved run (a file with its output, its log or a
review of it), or code (a file, the symbol that is worth keeping and its
revision). Read that source and, in the graph, only the nodes it concerns
(`forma query node <ref>` and `forma query neighbours <ref>`). Capture what the
source shows. Do not capture a whole file, and do not add what it ought to have
had.

| The source shows | Draft |
|---|---|
| A choice a run made, or one a bad run shows was needed: a name, a limit, a way of failing, a trade | A `decision` (`"status": "accepted"`) about the smallest node it concerns (its `about` holds that node's ID, its `parent` is the scope it was written in), whose prose file says what was chosen, why, and what in the run shows it. If the source does not make the reason clear, a `question` instead, with its options and an `undo` |
| The shape of the data the code keeps: its records, fields and relations | A `data-model` node with its `entities`, or entities added to the data model that already holds them |
| The signature of an operation the code offers | An `exposes` entry on the node that owns it: `names` (a list; terms that share one promise or budget are one entry), and `takes` and `fails` (lists), `gives` (one string) and `promise` as the code has them. Each error name is a term the node exposes too |
| A way of building a kind of node that is worth building the same way again, with code that does it well and code that does it badly | A pattern folder |

A captured data model is its own `data-model` node, with its `entities` and
its `from`. Do not add it as an entity inside a node that exists. Capture adds
nodes. The only existing node it changes is the one a signature is added to, and
only when the request names that signature or its owner: it adds the `exposes`
entry, the `requires` it needs and the `from`, and edits no other field of that
node and no other node. It never edits, renames or removes any other node.

## Say where it came from

Every node or record the skill writes carries one `from` field, and so does the
pattern.

- From a run: the run's file, as the author named it, and the place in it, such
  as `"from": "inputs/run.txt, the retry loop"`.
- From code: the symbol and its revision, such as `"from": "retry.Backoff @
  4c1e9b2"`. The revision is the one the author gave. If none was given, read it
  with `git rev-parse --short HEAD` in the code's repository. If there is no
  repository and none was given, write the symbol with `@ unknown` and say so in
  the report. Never make a revision up.

An edit to a node that exists (a signature added to an `exposes`) adds its
`from` to that node, and changes no other field of it.

## A pattern folder

Write it in the folder the author names, outside `graph/`. If the request
names no folder, do not ask: write it to `patterns/<name>/` in the project,
with its `pattern.json`, its purpose file and its example files, and say in the
report that the pattern is there and that the author can move it. The folder is
named by the pattern.

```json
{
  "forma": "pattern",
  "version": 1,
  "name": "bounded-lookup",
  "patternVersion": "1",
  "kind": "library",
  "skeleton": "exposes one lookup operation that takes the query and a limit\ngives a list of the records found, never more than the limit",
  "rules": [
    "The operation takes a limit and never returns more records than it.",
    "An empty query fails with a named error."
  ],
  "class": "budget",
  "from": "lookup.Find @ 4c1e9b2",
  "purpose": "purpose.md",
  "good": "good/lookup.go",
  "bad": "bad/lookup.go",
  "files": [
    {"path": "purpose.md", "type": "prose"},
    {"path": "good/lookup.go", "type": "example"},
    {"path": "bad/lookup.go", "type": "example"}
  ]
}
```

- `name`, `patternVersion`, `kind` (the kind of node it applies to),
  `skeleton`, `rules` (one or more), `purpose`, `good` and `bad` are all
  required, and the last three are listed files (`purpose` as `prose`, the
  others as `example`). `class` and `flagged` set the starting
  disposability class and flag of a node that follows it; write them only when
  the source supports them. `patternVersion` is `"1"` for a new pattern.
- `good` and `bad` are paths to real source files in the pattern's folder. The good example is the code worth keeping, or the part
  of it that shows the rules, copied as it is. The bad example is the run's wrong
  output, or the smallest code that breaks the rules. Write both as files.
- Run `forma lint <the pattern folder>` until it has no errors. It checks the
  fields and that both example files exist. It does not build the examples: say
  in the report that the author must, and do not claim they compile.
- Do not write a `pattern` field on nodes of the graph: pinning a project to a
  pattern is the author's call.

## Steps

1. Make the base. `forma lint` must have no errors; if it has, report them and
   stop.
2. Read the source, decide the drafts, and write them: graph edits in place, a
   pattern folder.
3. `forma fmt graph` for the new nodes' IDs, then `forma lint` until no errors,
   and `forma lint` on each pattern folder.
4. `forma impact --json . "$base"` and the text form for the report. Read
   `lostRules` in it: list each lost rule with the request that removes it, and
   restore one nobody asked to drop, before reporting. A capture adds to the
   graph, so it loses no rule the request did not name.
5. Leave statuses alone: a new decision is written `accepted`, a new question
   `open`, and only `forma record` moves one later. Park no node. Hand back the diff and the
   files, and stop. Do not commit.

## Report

Add these keys to the report's closing `json` block:

```json
{
  "skill": "capture",
  "base": "/tmp/base.x1",
  "lint": {"errors": 0, "warnings": 2},
  "source": "code",
  "drafts": [
    {"kind": "signature", "node": "tic-tac-toe.game", "from": "game.Undo @ 4c1e9b2"},
    {"kind": "pattern", "file": "patterns/bounded-lookup/pattern.json", "from": "lookup.Find @ 4c1e9b2"}
  ],
  "impact": {},
  "lost": []
}
```

`source` is `run` or `code`. Each draft has a `kind` of `decision`,
`data-model`, `signature` or `pattern`, the `from` it carries, and the dotted
name of its `node` (a signature names the node it was added to) or, for a
pattern, its `file` relative to the project. The value of `impact` is the whole
JSON object that `forma impact --json` printed, pasted as is and unchanged,
however long; a separate block or a pointer to it does not count. `lost` has one
entry for each rule left in the impact's `lostRules`, with the `request` that
removes it, and `[]` when none is. In the text,
say what the author should check against the source and which examples need
building.
