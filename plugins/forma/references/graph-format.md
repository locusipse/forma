# The graph files, in brief

A project keeps its architecture graph in `graph/`, written in KDL version 2.
This page is what a skill needs to write it; the repository's graph guide has
the full rules. Run `forma lint` after every edit: it is the authority.

## Files

- `graph/atlas.kdl` is required. It holds the system nodes, the outside nodes
  (what the system uses and does not own), what requires what between them,
  and records about the whole product.
- `graph/<system>.kdl`, named for a system, holds that system's components,
  the features that land on them, and the records about them. Inside it a
  node's name is qualified by the system's name, so `board` in
  `tic-tac-toe.kdl` is `tic-tac-toe.board`. Write every reference
  (`requires`, `about`, `cites`) to such a node with the qualified name, from
  inside the file too: `requires "tic-tac-toe.board"`.
- A file holds only `node` lines. A line commented out with `/-` is ignored.
- `graph/placement.kdl` maps nodes to code. Leave it alone unless asked.

## A node

```kdl
node "search" kind="library" {
    intent "Turns search text into a list of books."
    requires "catalog.model" {
        uses "Book"
    }
    exposes "find-book" {
        takes "text"
        gives "list-of Book"
        promise "Every word of a title finds the book."
    }
    invariant "A title match ranks above a match on another field."

    node "ranking" kind="library" {
        intent "Orders the books found, best match first."
    }
}
```

A node has a name (no dots), a kind and an ID. Leave `id` off a new node:
`forma fmt` mints it. Never write or change an ID by hand. A node written
inside another is part of it and is named after it with a dot
(`catalog.search.ranking`).

| Kind | Holds |
|---|---|
| `system` | Something that runs or ships |
| `service`, `library`, `command-line`, `data-model` | The components inside a system |
| `outside` | A third-party service or resource; never regenerated |
| `feature` | What someone or something can do. Needs `audience="product"` or `"internal"`. Owns and exposes nothing; `requires` the components it lands on |
| `decision`, `proposal`, `question` | Records |

## Lines inside a node

| Line | Meaning |
|---|---|
| `intent "<text>"` | What the node is for |
| `owns "<thing>"...` | What it alone is responsible for |
| `exposes "<term>" { promise ...; takes ...; gives ...; fails ...; budget "<measure>" under="<limit>" }` | What it shows to others, with its contract |
| `requires "<ref>" { uses "<term>" }` | A node it may use, and which of that node's exposed terms it relies on |
| `invariant "<text>"` | What must always hold |
| `accept "<text>" { given "..."; when "..."; then "..." }` | On a feature: a line that proves the behaviour |
| `pattern "<name>" version="<v>"` | The pattern it follows. Never invent one: use a pattern a sibling of the same kind already names, or leave the line out |
| `entity "<Name>" { field "<n>" type="<type>"; belongs-to "<Name>" }` | On a data model |

A type is `text`, `whole`, `number`, `truth` or `bytes`, `list-of <type>`,
`optional <type>`, or a term some node exposes. A data model's entity is a
term only when the data model exposes it. A name after `fails` is a type
too: expose each error name as a term (`exposes "SquareTaken"`) on the node
that raises it. Anything else is an `unknown-type` error.

A `requires` may name a component or an outside node, not a feature or a
record, and not a node written inside another node unless the requirer is
inside that parent: require the parent and let the parent expose it.

## Records

```kdl
node "keep-score" kind="question" status="open" undo="cheap" {
    about "tic-tac-toe"
    option "Keep a running score across games."
    option "Keep no score."
    recommend "Keep no score."
    text #"""
        Should the game keep score from one game to the next?
        """#
}
```

| Kind | Needs |
|---|---|
| `question` | `status="open"` or `"answered"`, at least one `option`, `undo="cheap"`, `"costly"` or `"one-way"`, at most one `recommend`, and `about "<ref>"` for the smallest node it concerns |
| `decision` | `status="accepted"` or `"superseded"` and at least one `about`; a superseded one has `superseded-by` |
| `proposal` | `status="open"`, `"accepted"` or `"rejected"` |

Write a new record with its first status (`open` for a question, `accepted`
for a decision). After that only `forma record <ref> <status>` changes a
status; never edit one by hand.

## A pattern file

A pattern says what a good node of one kind looks like. It is a separate KDL
file, outside `graph/`, with real source files beside it as its examples. Check
it with `forma lint <the file>`: the required lines are there and both example
files exist. The program builds nothing.

```kdl
pattern "bounded-lookup" version="1" {
    purpose "What a node of this kind is for."
    kind "library"
    skeleton "What it exposes, takes, gives and fails with."
    rule "A rule a node that follows it must meet."
    class "budget"
    from "lookup.Find @ 4c1e9b2"
    good "good/lookup.go"
    bad "bad/lookup.go"
}
```

`purpose`, `kind`, `skeleton`, `rule` (one or more), `good` and `bad` are
required. `class` (`burn`, `budget` or `migrate`), `flagged` and `from` are
optional. `good` and `bad` are paths inside the pattern file's folder.

## What lint says

Errors fail the graph: an unknown kind, a feature with no audience, a
reference to nothing, a bad type, a record missing what its kind needs, a
reach into a nested node. Warnings do not fail it and are the mechanical gaps
that `forma query gaps` lists: `no-evals` (no `accept`, `invariant`,
`promise` or `budget`), `no-contract` (a `requires` with no `uses`),
`unexposed` (a `uses` the required node does not expose) and `no-pattern`.
