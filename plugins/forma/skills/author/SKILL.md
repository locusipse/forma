---
name: author
description: Use Forma Author to turn a dictated description of a system into a rough architecture graph in graph/ (node folders), with its parts, features and open questions, ready to lint.
---

# Author

Follow the shared [loop for changing a graph](../../references/graph-loop.md)
and write the files as [the graph format](../../references/graph-format.md)
describes. This skill is for a description that has no graph yet, or that adds a
system to one. It does not write Markdown specs: those are the other six
skills.

Read the description as it was said: it may ramble, repeat itself or leave
things out. Do not ask the engineer to restate it. Work from it once, and put
what it leaves open into the graph as questions.

## What to write

1. **The system.** One `system` node folder under the product, with an
   `intent` and any invariant the description states for the whole. In a
   project with no graph, the product node comes first: one `product` node,
   named for the project, that every system and outside node takes as its
   `parent`. Its prose file holds the product's background: what the
   description says about the whole and its purpose. Put what the system uses but does not own (a web service, the
   clock, the file system) in `outside` nodes, with an `intent` and what they
   expose.
2. **The parts.** Put the components in node folders whose `parent` is the
   system: a `service`, `library`, `command-line` or `data-model` for each
   distinct job. For each, write its `intent`, what it `owns`, what it
   `exposes` (name the operations and what they take, give and fail with) and
   what it `requires` (with the `uses` that say which exposed terms it relies
   on). Prefer a few parts with one job each. Do not make a part the parent of
   another unless the description says the inner one matters.
3. **The features.** One `feature` node for each thing the description says
   someone can do. Give it `"audience": "product"` (or `"internal"` for something
   only the team sees), `requires` the components it lands on, and at least one
   `accept` entry with its `given`, `when` and `then`, written as something an
   observer could check. A feature with no `accept` entry is unfinished: write
   it or leave the feature out and ask about it.
4. **The questions.** Where the description is silent or undecided on
   something a builder would have to choose, add a `question` record about the
   smallest node it concerns (its `parent` is the scope it was written in,
   the product for a question about the whole; its `about` holds the node's ID,
   and its prose file the question): two or more `options`, a `recommend` if the
   description leans one way, and `undo` set to `cheap`, `costly` or
   `one-way`. Do not decide it. Keep each question to one choice.

Rough is fine: the graph is a first draft that the engineer will sharpen with
the gap check. Do not pad it. Do not invent a pattern, a budget, a name the
description does not support or a decision it does not state. If the
description names a thing without saying what it does, record a question, not
a guess.

## Steps

Follow the loop. In an empty project there is no base. If a graph already
exists, make the base before the first edit and add to it without changing
existing nodes. Then:

1. Write the node folders a layer at a time (the product, then the systems
   and outside nodes, then the components, then the features and records),
   running `forma fmt graph` after each layer so the next can name the IDs
   it printed, and `forma lint` until there are no errors.
2. With a base, run `forma impact` and put its output in the report, and read
   `lostRules` in it: list each lost rule with the request that removes it, and
   restore one nobody asked to drop, before reporting. Adding to a graph loses
   no rule. Without a base, say the graph is new.
3. Leave statuses alone: a new question is written `open`, and only
   `forma record` moves it later. Park no node: that is the author's call.

## Report

Add these keys to the report's closing `json` block:

```json
{
  "skill": "author",
  "base": null,
  "lint": {"errors": 0, "warnings": 4},
  "system": "tic-tac-toe",
  "components": ["board", "rules"],
  "features": ["place-a-mark"],
  "questions": ["keep-score"]
}
```

`base` is a path when a graph already existed, and then the block also has
`impact`: the whole JSON object that `forma impact --json` printed, pasted as
is, however long; a separate block or a pointer to it does not count. With a base
the block also has `lost`, one entry for each rule left in the impact's
`lostRules`, with the `request` that removes it, and `[]` when none is. In the text, say what the draft assumes and which questions the
engineer should answer first.
