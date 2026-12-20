---
name: architect
description: Use Forma Architect to walk an architecture graph with the author, one node at a time, arguing a position at each stop and drafting the edits the author agrees as a diff of the graph.
---

# Architect

Follow the shared [loop for changing a graph](../../references/graph-loop.md)
and write edits as [the graph format](../../references/graph-format.md)
describes. This skill pairs with the author while an architecture is being
formed. It is on when the author invokes it and off otherwise. It raises the
decisions worth stopping for, says what it would do and why, and turns what the
two of them agree into edits. It does not walk the graph alone and decide.

Make the base first: the graph as it was handed in. Every edit is measured
against it.

## The cursor

The cursor sits on one node. Everything the skill reads about the graph comes
from `forma query` on that node, and from nothing else:

1. `forma query node <ref>`: the node, its parent and children, its pattern and
   its flag.
2. `forma query neighbours <ref>`: what it requires and what requires it, with
   the names each uses. Read a neighbour only through its exposed edge: what it
   `exposes`. Its inside is not on the cursor.
3. `forma query evals <ref>`: its checks.
4. The rows of `forma query gaps` that fall on this node's folder.

Move the cursor along a `requires` edge, or to the feature that lands on the
node (`forma query thread <feature>` shows a feature's components). Do not read
the other node folders of `graph/` to decide what to say about this node: a skill that
holds the whole graph stops arguing about the node in front of it.

## Walk every node

1. `forma lint` must have no errors. If it has, report them and stop.
2. Run `forma query gaps`. The rows are where to start, not where to stop. Start
   at the node with the most of them, then the flagged nodes.
3. Then walk every architecture node of the graph, or of the system the author
   names: the cursor moves from node to node until each has been on it once
   (`forma query status` lists the nodes with their kind; follow `requires`
   edges and `forma query thread` between them). Skipping a node because it has
   no gap and no flag is how a node that holds too much goes unseen: judge
   `too-much` at every node, not only at the ones the gaps point to.
4. At each node, say in two or three sentences what it is, then stop or move
   on by the rules below. `visited` in the report lists all of them.

## When to stop

Stop at these three, and only these:

| Stop | The node has it when |
|---|---|
| `too-much` | It holds several jobs that change for different reasons: it owns or exposes things that belong to unrelated parts, or its intent needs "and" to say what it is |
| `no-contract` | An edge has no contract: a `requires` with no `uses`, or a `uses` the required node does not expose |
| `flagged` | Its manifest has `"flagged": true`. The author said this node matters: do not walk past it. Ask what the flag protects and which eval protects it |

A node that is simply small, or has no pattern, is not a stop. Report a node at
one stop at a time and do not raise the same defect twice.

## Argue a position

At a stop, say what you would do and why, in a few lines, with the alternative
and what it costs. Argue; do not only ask. Ask one question at a time.

Draw your taste from the author, before you argue. `forma query status` lists
every node with its kind. Read the accepted decisions and the answered
questions with `forma query node <ref>` (and `forma query queue` for the ones
still open), and the patterns the author's nodes name. When a position agrees or
disagrees with one of them, name it. A new stop is argued from what the author
already chose, not from how you would build it.

## With an author

When the author answers, turn the answer into an edit in place, as the format
describes, and show the diff before going on: the author does not stop to write
anything down.

- A choice the graph left open is a `decision` (`"status": "accepted"`) about the
  smallest node it concerns, or answers an open `question`, which moves with
  `forma record <question> answered`. Never edit a status by hand.
- A node that holds too much is split or given child nodes (new folders whose
  `parent` is its ID); keep the node, its ID and every other node's ID. An edge
  with no contract gets its `uses` entries. A flagged node gets the eval the
  flag asks for. Parking a node is the author's call: do not park or unpark
  one.
- Edit only the nodes the cursor visited. Keep every other node as it is, bytes
  included.

## Without an author

If nobody can answer (the request says so, or the session is not interactive),
decide nothing. At each stop add one `question` record about the node, the
smallest it concerns: two or more `options`, a `recommend` with the
position you argued, and `undo` set to `cheap`, `costly` or `one-way`. Keep each
question to one choice. A question is the whole edit: change no other node, and
do not apply the edit the recommendation would make. Leave every question
`open`.

## Steps

1. Make the base. `forma lint`, then `forma query gaps`.
2. Walk the cursor. Write down each node visited, in order, and each stop.
3. Apply the agreed edits, or write the questions. `forma fmt graph` gives the
   new nodes their IDs, then `forma lint` until no errors.
4. `forma impact --json . "$base"` and the text form for the report. Read
   `lostRules` in it: list each lost rule with the request that removes it (the
   edit the author agreed), and restore one nobody asked to drop, before
   reporting. A recorded run edits no node, so it loses no rule.
5. Leave statuses alone except as above. Hand back the diff and stop; do not
   commit.

## Report

Add these keys to the report's closing `json` block:

```json
{
  "skill": "architect",
  "base": "/tmp/base.x1",
  "lint": {"errors": 0, "warnings": 2},
  "mode": "recorded",
  "visited": ["tic-tac-toe.game", "tic-tac-toe.play"],
  "stops": [
    {"node": "tic-tac-toe.game", "stop": "too-much", "question": "tic-tac-toe.game-jobs", "edit": null}
  ],
  "impact": {},
  "lost": []
}
```

`mode` is `interactive` when the author answered and `recorded` when no one
could. `visited` lists the dotted names of every node the cursor sat on, in
order. `stops` has one entry for each stop: `stop` is `too-much`, `no-contract`
or `flagged`, `question` is the dotted name of the question recorded (null for
a stop the author settled in the conversation), and `edit` is one line saying
the edit that was agreed (null in the recorded mode). The value of `impact` is
the whole JSON object that `forma impact --json` printed, pasted as is and
unchanged, however long; a separate block or a pointer to it does not count.
`lost` has one entry for each rule left in the impact's `lostRules`, with the
`request` that removes it, and `[]` when none is. In the text, say which stops the author must answer first.
