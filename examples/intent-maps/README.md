# The test ladder

Four small games, each picked to exercise parts of the intent-map design
the one before could not. Each is a system folder: `intent/` and
`targets/`. `TestLadder` in `internal/cli` validates every rung,
partitions it, and projects it in both shipped shapes.

| Rung | Folder | Target | What it exercises |
|---|---|---|---|
| 1 | [tic-tac-toe](tic-tac-toe/) | `terminal-c`, `web` | Three domains and one hard boundary: operations and calls, shared terms, rule ids, a frozen interface |
| 2 | [boggle](boggle/) | `terminal-c` | A random board, a countdown and a word list: resources and their bindings, a schedule actor, quality limits |
| 3 | [minesweeper](minesweeper/) | `web` (TypeScript) | Hidden state the view must not reveal and a cascading reveal: what an operation may give out, a policy on two domains, features that touch another domain |
| 4 | [chess](chess/) | `go` | A large rule set with special moves and notation: nested domains, features that touch several domains, a map over several files |

Tic-tac-toe is the design's worked example, kept as written. Boggle,
Minesweeper and chess were written for change P-94 to exercise the
program; their rules are plausible statements of each game, not reviewed
requirements, and each parks one feature to exercise parking. They are kept
in `forma fmt`'s layout.

The design's fifth rung, Centurion, a real system read with `forma
extract`, is not here.

[desktop](desktop/) is not a rung: it is the design's project of several
systems, a graphical tic-tac-toe (`game`) that requires an engine of its
own (`engine`), with an `atlas.kdl` at its root. `TestAtlas` validates
it, partitions and projects each system with the atlas, and checks that a
call into the engine carries the engine's signature;
`TestAtlasViolations` breaks each rule the atlas adds once. Like the
three later rungs, it was written for change P-94 and its rules are not
reviewed requirements.

In chess, `rules` has `uses` lines for the domains nested in it: the
validator does not let a domain call into its own nested domains without
one.
