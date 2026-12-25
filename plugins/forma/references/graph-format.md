# The graph folders, in brief

A project keeps its architecture graph in `graph/`, one folder for each node,
each with a JSON manifest. This page is what a skill needs to write it; the
repository's graph guide has the full rules. Run `forma lint` after every
edit: it is the authority.

## Files

- `graph/<ID>/node.json` is one node. The folder is named by the node's ID and
  the folders are flat: a node's place in the graph is its `parent` field, not
  the folder it is in. Move a node by changing `parent`; rename it by changing
  `name`. Remove a node by deleting its folder (`rm -r graph/<ID>`, one folder
  per call); its children are in folders of their own, found by `parent`, so
  remove them too, deepest first, and remove or change every reference to a
  removed ID first so `forma lint` stays clean.
- Every other file in a node's folder is listed in its manifest's `files`, as
  `{"path": "text.md", "type": "prose"}`. The types are `prose`, `example`,
  `exact-text`, `verdict`, `diagram` and `migration`, and `change` and
  `report`, which `forma propose` writes in a proposal. An unlisted file, a
  listed file that is missing and a type outside the list are lint errors.
  Names that start with a dot are ignored.
- There is one node of kind `product`, with no parent. Every system and
  outside node has it as its parent; every other node has the system or the
  component it is a part of. A record's parent is the scope it was written
  in.
- A reference inside a manifest (`parent`, `requires[].node`, `about`,
  `supersedes`, `supersededBy`, `cites[].ref`, a placement's `node`) is a full
  ID, never a name.
- `graph/placement.json` maps nodes to code. Leave it alone unless asked. In a
  project folder (it holds `project.json`) each place also names its
  `repository`, and its path is relative to that repository.
- A `requires` entry with `project` and `item` is a link to something another
  project exposes, and an `exposes` entry's `id` is what such a link names.
  Leave both exactly as they are: `forma` writes them.
- Notes and comments about a node are not kept in the graph: they are in the
  notes database, keyed by the node's ID. Write no `notes` field.

## A node

`graph/<ID>/node.json`:

```json
{
  "forma": "node",
  "version": 1,
  "kind": "library",
  "name": "ranking",
  "parent": "<ID of the node it is part of>",
  "intent": "Orders the books found, best match first.",
  "requires": [
    { "node": "<ID of the node it uses>", "uses": [{ "name": "Book" }] }
  ],
  "exposes": [
    {
      "names": ["find-book"],
      "takes": ["text"],
      "gives": "list-of Book",
      "promise": "Every word of a title finds the book."
    }
  ],
  "invariants": ["A title match ranks above a match on another field."],
  "files": []
}
```

A node has a name (a plain label with no dot, unique among the nodes of its
parent), a kind and an ID. The program works out the full dotted name from the
parents (`catalog.search.ranking`); that is what a person types, not what a
manifest holds.

**New nodes.** Write a new node's folder under any name (`graph/draft-ranking/`)
with no `id`. `forma fmt` mints the ID, writes it in the manifest and renames
the folder to it, and prints the ID. Never write or change an ID by hand. A
child's `parent` needs the parent's ID, so write the nodes a layer at a time:
parents first, `forma fmt`, then the nodes that name them (take each ID from
what `forma fmt` printed: `assigned id ...`; `forma id <name>` finds a node
only once the graph lints).

| Kind | Holds |
|---|---|
| `product` | The one root of the graph; its prose file is the product's background |
| `system` | Something that runs or ships |
| `service`, `library`, `command-line`, `data-model` | The components inside a system |
| `outside` | A third-party service or resource; never regenerated |
| `feature` | What someone or something can do. Needs `"audience": "product"` or `"internal"`. Owns and exposes nothing; `requires` the components it lands on |
| `decision`, `proposal`, `question` | Records |
| `drop` | What a person put in the inbox, kept word for word. Only `forma drop` writes one; never edit or remove it. `unplaced` lists the lines nothing was drafted from |

## Fields of a manifest

| Field | Meaning |
|---|---|
| `intent` | What the node is for |
| `from` | One string: where the node came from (a run's file and place, or `symbol @ revision`). Written by Capture; leave an existing one as it is |
| `owns` | A list of what it alone is responsible for |
| `exposes` | A list of what it shows to others. Each has `names` (one or more terms that share the contract), and optionally `promise`, `takes` and `fails` (lists), `gives` (one string) and `budget` (`{"measure", "under"}`; `under`, the limit, is optional) |
| `requires` | A list of `{"node", "uses"}`: a node it may use, and which of that node's exposed terms it relies on |
| `invariants` | A list of what must always hold |
| `accept` | On a feature: a list of `{"name", "given", "when", "then"}` that prove the behaviour; each of the three is a list of at least one line |
| `pattern` | `{"name", "version"}`. Never invent one: use a pattern a sibling of the same kind already names, or leave the field out |
| `entities` | On a data model: a list of `{"name", "fields": [{"name", "type"}], "belongsTo": ["<Name>"]}` |
| `audience` | On a feature: `"product"` or `"internal"` |
| `class` | `burn`, `budget` or `migrate`: how replaceable the node's code is. Write it only when asked |
| `state` | `"kept"`: the node's code stands as it is. Write it only when asked |
| `flagged` | `true` on a node where the inside matters; leave an existing flag as it is |
| `status` | On a node that is not a record, `"parked"` leaves the node, and everything nested under it, out of the build plan and the projections; the node stays in the graph and queries still answer for it. An active node may not require a parked one, and the product node may not be parked. Parking is the author's call: a skill never parks or unparks a node |
| `files` | The other files of the folder, each `{"path", "type"}` |

A type is `text`, `whole`, `number`, `truth` or `bytes`, `list-of <type>`,
`optional <type>`, or a term some node exposes. A data model's entity is a
term only when the data model exposes it. A name in `fails` is a type
too: expose each error name as a term (`"names": ["SquareTaken"]`) on the node
that raises it. Anything else is an `unknown-type` error.

A `requires` may name a component or an outside node, not a feature or a
record, and not a node that is part of another component unless the requirer is
under that parent: require the parent and let the parent expose it.

## Records

A record is a node folder whose manifest has `"kind"` of `question`,
`decision` or `proposal`. Its `about` lists the IDs of the nodes it concerns,
and its text is a prose file the manifest lists:

```json
{
  "forma": "node",
  "version": 1,
  "kind": "question",
  "name": "keep-score",
  "parent": "<ID of the scope it was written in>",
  "status": "open",
  "undo": "cheap",
  "about": ["<ID of the smallest node it concerns>"],
  "options": ["Keep a running score across games.", "Keep no score."],
  "recommend": "Keep no score.",
  "files": [{ "path": "text.md", "type": "prose" }]
}
```

with `text.md` holding `Should the game keep score from one game to the next?`.

A record's other fields are `options` (a list of strings), `recommend` (one
string), `answer` (on an answered question, the option chosen, word for word), `undo`, `supersedes` and `supersededBy` (one ID each, a string), `cites` and `about` (lists).

| Kind | Needs |
|---|---|
| `question` | `status` `open` or `answered`, `options` (lint needs at least one; write two or more, the choices the engineer weighs), `undo` of `cheap`, `costly` or `one-way`, at most one `recommend`, and `about` |
| `decision` | `status` `accepted` or `superseded` and at least one `about`; a superseded one has `supersededBy` (an ID) |
| `proposal` | `status` `open`, `accepted` or `rejected`, and `about`. `forma propose` writes one that holds a change; never write or edit that change by hand |

A record cites another with `cites`: `[{"ref": "<ID>", "superseded": true}]`;
`superseded` is true only when the cited decision is superseded. Write a new
record with its first status (`open` for a question, `accepted` for a
decision). After that only `forma record <ref> <status>` changes a status;
never edit one by hand.

## A pattern folder

A pattern says what a good node of one kind looks like. It is a folder named
by the pattern, outside `graph/`, that holds `pattern.json`, a prose file for
its purpose and the real source files of its examples. Check it with `forma
lint <the folder>`: the required fields are there and every listed file
exists. The program builds nothing.

```json
{
  "forma": "pattern",
  "version": 1,
  "name": "bounded-lookup",
  "patternVersion": "1",
  "kind": "library",
  "skeleton": "What it exposes, takes, gives and fails with.",
  "rules": ["A rule a node that follows it must meet."],
  "class": "budget",
  "from": "lookup.Find @ 4c1e9b2",
  "purpose": "purpose.md",
  "good": "good/lookup.go",
  "bad": "bad/lookup.go",
  "files": [
    { "path": "purpose.md", "type": "prose" },
    { "path": "good/lookup.go", "type": "example" },
    { "path": "bad/lookup.go", "type": "example" }
  ]
}
```

`name`, `patternVersion`, `kind`, `skeleton`, `rules` (one or more), `purpose`,
`good` and `bad` are all required, and each of the last three is a listed file
(`purpose` as `prose`, the others as `example`). `class` (`burn`, `budget` or
`migrate`), `flagged` and `from` are optional.

## What lint says

Errors fail the graph: a kind that is not one of the set, a feature with no
audience, a reference to nothing, a bad type, a record missing what its kind
needs, a reach into a part of another component, an active node that requires
a parked one, a file the manifest does not list. Warnings do not fail it and
are the mechanical gaps that `forma query gaps` lists: `no-evals` (no
`accept`, `invariants`, `promise` or `budget`), `no-contract` (a `requires`
with no `uses`), `unexposed` (a `uses` the required node does not expose) and
`no-pattern`.
