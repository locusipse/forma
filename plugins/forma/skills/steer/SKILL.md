---
name: steer
description: Use Forma Steer to turn a requested change to a system into edits of its architecture graph, and report what the change makes stale with forma impact.
---

# Steer

Follow the shared [loop for changing a graph](../../references/graph-loop.md)
and write edits as [the graph format](../../references/graph-format.md)
describes. This skill turns one requested change ("let a player undo the last
move", "remove the daily reminder") into edits of the graph, and shows what the
edit touches. It changes the graph only; it does not write the code.

Make the base first: the graph as it was before the change.

## Make the change

1. Read the request, then the graph. Find the smallest set of nodes the change
   is about: the feature that states it, the components that must do it, the
   records it settles. Use `forma query neighbours <ref>` or `forma query
   thread <feature>` to see what lands on what.
2. Edit only what the request needs:
   - **A new behaviour** is a new `feature` (with `audience` and `accept`
     entries) that requires the components it lands on, and the new term on the
     component that provides it: an `exposes` entry with its contract, an entry of
     `invariants` the behaviour must keep.
   - **A changed behaviour** is an edit of the node that states it: its
     `accept`, `intent`, `exposes` or `invariants`. Keep the node's ID.
   - **A removed behaviour** is a removed feature, and the `exposes`, `uses`
     and `accept` entries only it needed. Keep a term another node still uses.
     Remove a node by deleting its folder, `rm -r graph/<ID>`, one folder per
     call. The folders are flat, so remove every node nested under it too (its
     own folder, found by `parent`), the deepest first, and remove or change
     every reference to a removed ID first so lint stays clean. A record about
     a removed node is kept, with its `about` pointed at a node that remains,
     or settled with `forma record` as above; never delete a record the
     engineer did not ask to lose.
   - **A choice the request makes** that the graph had open is a `decision`
     record (`"status": "accepted"`) that says what was chosen and why, in its
     prose file, with an `about` list of the nodes it concerns. If an open `question` is now answered, move it with
     `forma record <question> answered`; never edit a status by hand.
   - **A choice the request leaves open** is a new `question` record. Do not
     guess.
3. Leave every other node as it is, bytes included. Park and unpark nothing: a
   node's `parked` status is the author's, and an active node that requires a
   parked one fails lint, so ask rather than require one. A tidy-up nobody asked
   for is not part of the change. If the request cannot be made without
   changing a node outside the obvious set, change it and say why in the
   report.
4. `forma fmt graph` for the new nodes' IDs, then `forma lint` until no errors.

## Report the impact

Run `forma impact --json . "$base"` after the last edit and put its output in
the report unchanged, and the text form beside it. Then, in your own words,
say what the report means for this request: which units must be rebuilt, which
evals redone and why one you did not expect is in the list. If `forma impact`
lists a node you did not mean to touch, find out why and fix the edit.

Then read `lostRules` in it, the rules of the base graph that no node states
any more. List each lost rule with the request that removes it, and restore
one nobody asked to drop (put it back on the node that now holds the
behaviour), before reporting; run `forma lint` and `forma impact` again after a
restore. A request that collapses a region into its parent drops only the rules
it says it drops: carry every other invariant, accept line, promise, budget,
`fails` entry and exposed term of the nodes you remove onto the node that
absorbs them. A rule the request makes untrue is not kept: a promise that says each type is
"the part's own" when the parts are gone, an invariant the new behaviour
breaks. Reword it to what is now true, or remove it, and list it in `lost` with
the request that makes it untrue; a rule the request leaves true stays word for
word.

## Report

Add these keys to the closing `json` block:

```json
{
  "skill": "steer",
  "base": "/tmp/base.x1",
  "request": "Let a player undo the last move.",
  "lint": {"errors": 0, "warnings": 0},
  "touched": ["tic-tac-toe.game", "tic-tac-toe.undo-last-move"],
  "impact": {},
  "lost": [
    {"kind": "invariant", "text": "A move is final.", "node": "tic-tac-toe.game",
     "request": "Let a player take back the last move: a move is no longer final."}
  ]
}
```

`touched` lists the dotted names of the nodes the skill added or edited, and
the value of `impact` is the whole JSON object that `forma impact --json`
printed, pasted as is and unchanged, however long; a separate block or a
pointer to it does not count. `lost` has one entry for each rule left in the
impact's `lostRules`, with the `request` that removes it, and `[]` when none
is. List the open choices the engineer must make
before the change is done, if any.
