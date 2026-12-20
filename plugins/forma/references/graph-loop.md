# Change a graph and hand back the diff

The graph skills that change a graph (author, gap-check, steer, architect and
capture) work the same way. The skill edits the node folders in place. The
author then reads the result as an ordinary diff and accepts it, corrects it or
rejects it. The skill never commits. Shape check, the sixth, edits nothing: it
follows the first and last steps and the report, and has no base.

The `forma` program must be on the PATH. If `forma lint` is not found, stop
and say so: do not write the graph without it. The program calls no model; it
checks, mints IDs and measures a change.

Run each shell command in a call of its own, in the current folder: no `cd`,
`;`, `&&` or pipe, because a host that allows `forma` and a few other commands
allows each only when it is the whole command. Give a command the paths it
needs, and read files with the host's read tool instead of `cat`.

## The loop

1. **Find the project.** Its graph is in `graph/` (the folder of node folders,
   one `<ID>/node.json` for each node). Work in the project folder the engineer names, else the
   current one. Edit only files under `graph/`, and only the nodes the job
   needs.
2. **Make a base before the first edit.** The base is a folder that holds the
   graph the skill started from. Copy it:

   ```sh
   base=$(mktemp -d)
   cp -R graph "$base/graph"
   ```

   To start from a commit instead (the engineer names a ref, or the working
   copy already differs from it), `git archive <ref> graph | tar -x -C "$base"`
   makes the same folder. Say in the report where the base is and what it
   holds. If the project has no graph yet, there is no base: every node is new
   and `forma impact` does not apply.
3. **Edit** the files in place, following [the graph format](graph-format.md).
   Write new nodes without `id`, in a folder of any name, a layer at a time:
   a node's `parent` and every reference is an ID, so mint a parent before
   writing what names it.
   **Remove a node** by deleting its folder: `rm -r graph/<ID>`, one folder
   per call. The folders are flat, so a node's children are not inside its
   folder: find every node nested under it (its own folder, found by
   `parent`, and theirs in turn) and remove those too, the deepest first. Before
   the first `rm`, remove or change every reference to a removed ID
   (`parent`, `requires`, `about`, `supersedes`, `supersededBy`, `cites`, a
   placement) in the nodes that stay, so `forma lint` stays clean. A record
   about a removed node, or nested under it, is kept (give it a `parent` and
   an `about` that remain) or moved with `forma record`, as the skill says.
4. **Mint IDs.** `forma fmt graph` gives every node without an ID one, names
   its folder by it, prints it and changes nothing else. Do not write an ID
   yourself.
5. **Lint.** `forma lint` must report no errors. Fix every error the edit
   caused and run it again. Warnings are not errors: report the ones that
   remain.
6. **Measure.** With a base, run `forma impact --json . "$base"` (flags come
   before the folders) and keep its output; run `forma impact . "$base"` for
   the text the engineer reads. Run it after the last edit, never before: the
   report must describe the files as they are handed back.
   Then read its `lostRules`: each rule (an invariant, an accept line, a
   promise, a budget, an entry of an exposure's `fails`, an exposed term or an
   accepted decision) that the base graph states and no node of the current
   graph does. List each lost rule with the request that removes it, and
   restore one nobody asked to drop (state it again on the node that now holds
   the behaviour), then run `forma lint` and `forma impact` again, before
   reporting. A rule moved to another node, with the same words, is not lost. A
   rule the request makes untrue is reworded or removed, not kept, and is
   listed with the request that makes it untrue.
7. **Move a record's status with `forma record <ref> <status>`**, and with
   nothing else. A question goes from open to answered, a proposal from open to
   accepted or rejected, a decision from accepted to superseded (with `--by`).
   Never edit a status by hand, and never move one the engineer did not
   settle. The program refuses any other move; do not work around the refusal.
   The other status, `parked` on a node that is not a record, is the author's:
   a skill never parks or unparks a node. A parked node, and everything
   nested under it, is out of the build plan and the projections, and an
   active node may not require it (`forma lint` fails it).
8. **Report** and stop. Hand back the diff for the author to accept, correct
   or reject. Do not commit, and do not revert an edit the author has not
   rejected.

A skill that cannot decide something the graph needs adds a `question` record
about the smallest node that covers it, with the options it considered, its
recommendation and what it costs to undo. It does not invent the answer.

## The report

Write the report to the file the engineer names (default `forma-report.md` in
the project folder, outside `graph/`). Start with what changed in a few
lines, then what the engineer must decide, then the text output of `forma
lint` and `forma impact`. End the file with one fenced `json` block, the last
in the file, so a program can read it. Its keys are the skill's own and are
listed in the skill; every report also has:

```json
{
  "skill": "<author|gap-check|steer|architect|capture|shape-check>",
  "base": "<the base folder's path, or null when there was no graph>",
  "lint": {"errors": 0, "warnings": 0}
}
```

Where the skill ran `forma impact`, the value of the block's `impact` key is
the whole JSON object that `forma impact --json` printed, pasted as is and unchanged, however
long. A summary, a separate block above it or a pointer to one ("see the JSON
above") does not count.

The same skills add a `lost` key: one entry for each rule left in the
`lostRules` of the pasted impact, and no other, each with the rule's `kind`
and `text` as the impact gives them, the dotted name of its `node`, and the
`request` that removes it, in a sentence that names what the author asked:

```json
"lost": [
  {"kind": "invariant", "text": "A move is final.", "node": "tic-tac-toe.game",
   "request": "Let a player take back the last move: a move is no longer final."}
]
```

`"lost": []` when no rule is lost. A rule nobody asked to drop is restored
first, so it is in neither the impact nor the list.
