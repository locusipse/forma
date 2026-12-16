# The architecture graph

A project can describe its architecture as a graph of nodes written in KDL
version 2: its systems, the components inside them, the features that land on
them, and the decisions, proposals and open questions about them. The `forma`
program reads the graph, checks it and gives each node its ID.

This guide covers what the program does today: `forma lint`, `forma fmt` on a
graph, `forma id`, the derived SQLite view with `forma view`, `forma query`
and `forma note`, and the level four specs and the build plan with `forma spec`
and `forma plan`. The intent-map commands in the
[intent-map guide](intent-maps.md) still work and are not changed by the graph.
They stay until a later change removes them.

## The files

A project keeps its graph in a `graph/` folder:

```text
lending-desk/
└── graph/
    ├── atlas.kdl      level one: the systems, the outside nodes, what
    │                  requires what between them, records about the product
    ├── catalog.kdl    the components, features and records of catalog
    └── lending.kdl    the same for lending
```

`atlas.kdl` is required. Every other file is named for a system. It is one
graph: a name or an ID is found in any file. A system's file can also hold the
system's own node, as long as the atlas does not.

A file holds only `node` lines. A line commented out with `/-` is ignored.
A working example is in [examples/graph/lending-desk/](../../examples/graph/lending-desk/).

## A node

```kdl
node "search" kind="library" id="LIB-01a27f55-3574-7402-997d-e2304a7a1b68" {
    pattern "pure-library" version="1"
    intent "Turns search text into a list of books."
    requires "catalog.model" {
        uses "Book"
    }
    exposes "find-book" {
        takes "SearchText"
        gives "BookList"
        promise "Every word of a title finds the book."
        budget "Search 10,000 books" under="20ms"
    }

    node "ranking" kind="library" id="LIB-..." {
        invariant "A title match ranks above a match on another field."
    }
}
```

A node has a name, a kind and an ID. A node nested inside another is a part of
it. The name has no dot. A reference writes a nested node's name after its
parent's, with a dot: `catalog.search.ranking`. In a system's file every
top-level node is inside the system, so `engine` in `lending.kdl` is
`lending.engine`.

### Kinds

| Kind | ID prefix | What it is |
|---|---|---|
| `feature` | `FEAT` | What someone or something can do |
| `system` | `SYS` | Something that runs or ships |
| `service` | `SVC` | A component that runs on its own |
| `library` | `LIB` | A component other components link |
| `data-model` | `DM` | The entities a system keeps |
| `command-line` | `CLI` | A command a person types |
| `outside` | `OUT` | A third-party service or resource; never regenerated |
| `decision` | `ADR` | Why a change was approved |
| `proposal` | `PROP` | A change not yet approved |
| `question` | `Q` | A gap that needs the author |

A kind outside this set is an error (`unknown-kind`).

### Lines inside a node

| Line | Holds |
|---|---|
| `intent "<text>"` | What the node is for |
| `pattern "<name>" version="<v>"` | The pattern it follows |
| `requires "<ref>" { uses "<term>" access=... }` | A node it may use, and what it uses of it |
| `exposes "<term>"... { promise; budget "<measure>" under=...; takes; gives; fails }` | What it shows to others |
| `owns "<thing>"...` | What it alone is responsible for |
| `invariant "<text>"` | What must always hold |
| `accept "<text>" { given; when; then }` | On a feature or an architecture node: a line that proves it. The three children are optional. |
| `from "<provenance>"` | Where the node came from |
| `node ...` | A nested node |
| `entity "<Name>" { field "<n>" type=... ; belongs-to "<Name>" }` | On a data model |

A feature owns and exposes nothing. An outside node has only `intent`,
`exposes`, `from` and `invariant`. A record has the lines under
[Records](#records).

Properties on the `node` line, besides `kind` and `id`:

- `audience="product"` or `"internal"`: required on a feature, with no
  default (`no-audience`).
- `class="burn"`, `"budget"` or `"migrate"`: how replaceable the code of an
  architecture node is.
- `state="kept"`: the node's code stands as it is.
- `flagged=#true`: a node where the inside matters.

A line or property a node does not take is an error with its position
(`unknown-child`, `unknown-property`).

### Records

A decision, a proposal and a question are nodes. Their prose is a `text` line
with a multi-line raw string.

| Kind | Needs |
|---|---|
| `decision` | `status="accepted"` or `"superseded"`; at least one `about "<ref>"`; `superseded-by "<ref>"` when superseded. May have `supersedes "<ref>"`. |
| `proposal` | `status="open"`, `"accepted"` or `"rejected"` |
| `question` | `status="open"` or `"answered"`; at least one `option "<text>"`; `undo="cheap"`, `"costly"` or `"one-way"`. May have one `recommend "<text>"`; more is a `record-template` error. |

A record that lacks what its kind needs is a `record-template` error. A
record cites another with `cites "<ref>"`. To cite a superseded decision it
must write `cites "<ref>" superseded=#true`, or the citation is an
`uncited-supersede` error.

## IDs

Every node has an ID: its prefix, a hyphen and a version 7 UUID (RFC 9562) in
lowercase, such as `ADR-01a27f55-3574-7406-b795-240fc5787d24`. Only the
program mints one. IDs minted in turn sort by the time they were minted. The
short form is the prefix and the last eight characters, `ADR-c5787d24`.

An ID does not change when a node moves or is renamed.

## `forma lint [dir]`

`dir` is the project folder, or the `graph/` folder itself; it defaults to the
current folder. Lint prints every problem as
`file:line:column: severity: message [code]`, then a count. It exits 1 if
there is any error, 0 if there are none, and 2 if it cannot find or read the
graph.

Errors:

| Code | Means |
|---|---|
| `syntax` | The file is not KDL version 2 |
| `missing-atlas` | The folder has no `atlas.kdl` |
| `unknown-kind` | The kind is not in the set |
| `unknown-child`, `unknown-property` | A line or property the node does not take |
| `bad-value` | A wrong argument, property value or count, a name with a dot, a missing `kind` |
| `no-audience` | A feature has no `audience` |
| `no-id`, `bad-id`, `id-kind-mismatch`, `duplicate-id` | A node has no ID; its ID is not a lowercase version 7 UUID with a known prefix; its prefix is not its kind's; two nodes share an ID |
| `duplicate-name` | Two nodes have the same dotted name |
| `unknown-reference` | A reference names no node, or an ID ending that fits several |
| `unknown-system-file` | A file in the graph folder, other than `atlas.kdl`, is named for no system |
| `wrong-kind` | `supersedes` or `superseded-by` names a node that is not a decision; `requires` names a node that is not an architecture or outside node |
| `record-template` | A record lacks what its kind needs |
| `uncited-supersede` | A record cites a superseded decision without `superseded=#true` |

Warnings never fail the graph:

| Code | Means |
|---|---|
| `no-evals` | A node other than a record or an outside node has no `accept`, `invariant`, `budget` or `promise` |
| `no-contract` | A `requires` has no `uses` |
| `unexposed` | A `uses` names something the required node does not expose |
| `no-pattern` | An architecture node other than a system or an outside node has no `pattern` |

## References

`requires`, `about`, `supersedes`, `superseded-by` and `cites` take a
reference: a node's name (dotted for a nested node, such as
`catalog.search.ranking`) or any unique ending of an ID, with or without the
prefix and in any case. A name wins over an ending. An ending that fits two
IDs is an error.

`supersedes` and `superseded-by` name a decision. `requires` names an
architecture node or an outside node, not a record or a feature. `about` may
name any node. Another kind is a `wrong-kind` error.

## `forma fmt`

On a file or folder of the graph, `forma fmt` gives every node that has no ID
a freshly minted one, written after the node's other properties, and prints
each ID it assigned. It keeps the rest of the file as it was, including
comments, spacing and lines commented out. A node with an unknown kind gets no
ID. `--check` writes nothing and exits 1 if a file would change. Run `forma
fmt` before `forma lint` on a graph that was just written.

`forma fmt` treats a file as part of a graph when it sits in a folder that
holds a graph's `atlas.kdl` (one that does not open with an intent map's
`atlas` line), or when every line outside comments is a `node`; any other
file is formatted as an intent map. In a graph folder a line that is not a
`node`, such as the typo `nod "b"`, is left as it is, and `forma lint`
reports it.

## `forma id [dir] <ending>`

Prints the node whose full ID ends with the text, in any case and with or
without the prefix, on one line: its ID, kind, dotted name and `file:line`,
separated by tabs. When no node or several nodes fit, it prints the
candidates on the error stream and exits 1.

## The view and the notes

The program keeps two SQLite files in a `.forma/` folder in the project folder,
beside `graph/`. SQLite is part of the `forma` program: nothing is installed
and no C compiler is used. Both files are local to one checkout, so **ignore
the folder in git**: add `.forma/` to the project's `.gitignore`. The program
never edits `.gitignore`.

| File | Holds | Derived from the graph |
|---|---|---|
| `.forma/view.sqlite` | The nodes, edges, exposed names, evals and gaps of the graph | Yes. Delete it and it is built again |
| `.forma/notes.sqlite` | Notes people wrote about nodes | No. Never rebuilt, never committed, not part of the graph |

When `forma view`, `forma query` or `forma note` is given a folder, the
databases are in that folder's `.forma/`. When the folder is the graph folder
itself (a folder named `graph` that holds `atlas.kdl`), they are in its
parent's `.forma/`, so naming the project folder and naming `graph/` use the
same databases.

### `forma view [dir]`

Reads the graph and writes `.forma/view.sqlite` from it, replacing the old
one, then prints how many nodes, edges, evals and gaps it holds. It refuses a
graph with lint errors: it prints the problems as `forma lint` does, on the
error stream, writes nothing and exits 1. Warnings do not stop it; they become
the `gaps` query. It exits 2 if it cannot find or read the graph or write the
file.

The view holds only what the `.kdl` files say. Building it again from the
same files gives the same answers to the same queries, byte for byte, wherever
the folder is. The view records a hash of the files it was built from (their
names relative to the graph folder and their bytes) and the version of its own
tables.

| Table | One row for |
|---|---|
| `nodes` | A node: full and short ID, kind, dotted name, parent, system, file, line, intent, audience, class, state, flagged, pattern and its version, status and undo of a record, and the time in its ID |
| `edges` | A `requires` (with its `uses`), `about`, `supersedes`, `superseded-by` or `cites` line, per target |
| `exposes` | A name a node exposes, with its promises, budgets, `takes`, `gives` and `fails` |
| `evals` | An `accept`, `invariant`, `promise` or `budget` |
| `gaps` | A warning of `forma lint` |
| `meta` | The graph hash and the schema version |

A node's *parent* is the node it is nested in or, for a node at the top of a
system's file, the system. Its *system* is the system whose file or name it
sits under; a node in the atlas that is not a system has none. A file is
written relative to the graph folder, with slashes.

An eval has its own ID: the node's full ID, the kind and a count of that kind
in the node, in file order, such as `FEAT-01a27f54-...:accept:1`. The ID holds
while the node's lines do not move. A `promise` or `budget` is one eval of its
`exposes` line, and its subject lists the names that line exposes. Every eval
has the status `unknown` until a results file is loaded.

### `forma query [dir] <name> [arguments]`

Runs one named query and prints its answer as JSON (two-space indent, a
newline at the end). `dir` defaults to the current folder. If there is no view,
or a graph file has changed since the view was built, the query builds it first
(and refuses a graph with lint errors, as `forma view` does). An argument that
names a node is a name or any unique ending of an ID, as in
[References](#references). Every list is in a fixed order, so the same view
gives the same bytes.

| Query | Answers |
|---|---|
| `node <ending>` | One node with its fields, its parent, its children (nested nodes, and for a system the nodes at the top of its file), how many nodes it requires and how many require it, and its evals counted by status |
| `neighbours <ending>` | `requires`: what it requires, and `required_by`: what requires it, each with the names it uses; by name |
| `closure <ending>` | Everything it requires, directly or not, nearest first, with the number of `requires` edges that reach it; a cycle is followed once |
| `thread <feature>` | The same for a feature: every component it lands on, with `depth` 1 for those it names itself |
| `dependents <component>` | Every feature that lands on an architecture or outside node, directly (depth 1) or through the nodes between |
| `evals <ending>` | The checks of one node in file order: ID, kind, text, subject, `under` of a budget, the given, when and then of an accept, file, line and status |
| `queue [system]` | Open questions and open proposals, oldest first by the time in their IDs. With a system, those in its files or about a node of it |
| `gaps` | The warnings of `forma lint` as rows: file, line, column, code and message |

`thread` of a node that is not a feature, and `dependents` of one that is not
an architecture or outside node, exit 1, as does an ending that names no node
or several. A query that does not exist, or the wrong number of arguments,
exits 2, prints that query's usage when the name is right, and lists the
queries.

### `forma note [dir] add|list|export`

Notes are kept by the full ID of a node, so they follow a node that is renamed
or moved.

- `forma note add <ending> <text>` writes a note on a node and prints its
  number. The rest of the line is the text.
- `forma note list [<ending>]` prints one line per note, oldest first: number,
  short ID, name, time (UTC), `orphaned` or `-`, and the text. With an ending,
  only that node's notes; a node that has left the graph is still found by an
  ending of its ID.
- `forma note export` prints every note as a JSON array of
  `{id, node, text, at, orphaned}`.

A note survives a rebuild of the view, because the view is another file. When
its node is no longer in the graph, `list` and `export` flag it `orphaned`;
the note is never deleted, and the flag clears if the node comes back. When
the graph has lint errors, `list` and `export` do not check the notes against
it, because a file that does not parse gives no nodes: they show the flags as
they are stored and print a warning on the error stream.
`list` and `export` make no notes file if there is none.

## Specs and the build plan

Two commands project the graph into what a builder reads: one spec per
component, and the order to build the components in. They write into
`generated/` in the project folder, beside `graph/` and `.forma/`, never in the
graph folder. Naming the project folder and naming `graph/` give the same
files. Neither command reads code, calls a model or opens the view: both read
the `.kdl` files, refuse a graph with lint errors as `forma view` does (the
problems on the error stream, nothing written, exit 1), and write each file
through a temporary file and a rename. A projection is never edited by hand: a
wrong one is fixed in the graph and generated again. Warnings do not stop
either command.

### Units

A *unit* is one node of kind `service`, `library`, `data-model` or
`command-line`. A parent node with nested nodes is a unit, and so is each node
nested in it; its unit covers its own lines and not the nodes inside it. A
`system` and an `outside` node are not units, because nothing of them is built
here. A feature is not a unit either: it becomes one *change* to each unit in
its `requires` lines, however many lines name that unit, and a feature that
requires no unit makes no change. A decision, a proposal and a question are
not built.

### `forma spec [dir]`

Writes `generated/specs/<dotted-name>.md` for every unit, such as
`generated/specs/lending.loans.md`, and prints how many it wrote and how many
changed. A file whose bytes would not change is left alone. It removes the
`.md` files in `generated/specs/` that no unit owns, such as the spec of a
node that was renamed or deleted, and lists them; other files there stay. The
same graph gives the same bytes: a spec holds no time and no hash of the graph,
so a change to the graph changes only the specs it is about.

A spec holds, in this order:

| Section | Holds |
|---|---|
| Node | Name, full ID, short ID, kind, system, the node it is nested in, class, state and whether it is flagged |
| Intent, Pattern | The intent. The pattern's name and version as a reference only: patterns live in another repository and the program does not read them yet, which the spec says in one line |
| Owns, Invariants, Exposes, Entities | The node's own lines. Each `exposes` with its promises, budgets, `takes`, `gives` and `fails`; entities only for a data model |
| Evals | The eval rows of the node by their IDs (invariants, promises, budgets and accept lines), then the accept lines of each feature that lands on it, attributed to the feature. A feature's invariants are not the unit's evals |
| Features landing here | Each feature that requires the unit, with what it uses of it |
| Decisions | The accepted decisions about the node, the nodes it is nested in and its system, with their prose, as binding. A superseded decision is not given |
| Not decided | The open questions (with undo, options and recommendation) and the open proposals about the same nodes, marked as not binding. An answered question and an accepted or rejected proposal are not given |
| Requires | For each node the unit requires, one entry headed by its name and short ID and holding **only the interface it exposes**: the names the `requires` line uses, in the order written, or every name it exposes when the line uses none (several lines that require the same node are one entry, using the names of all of them, or everything it exposes if any of them uses none), each with its promises, budgets, `takes`, `gives` and `fails`. Nothing else of that node is given: not its intent, invariants, owns, entities, children, records or pattern |

A spec never holds code. A name a `requires` line uses and the required node
does not expose is the gap `forma lint` reports as `unexposed`; the spec gives
the name with nothing said of it.

### `forma plan [dir]`

Writes `generated/plan.json` and prints the number of units, waves and feature
changes. The units are ordered along their `requires` lines, from those that
require no unit, in *waves*: a unit is in the first wave after the waves of
every unit it requires. Units in one wave have no path of `requires` lines
between them and may be built at the same time. A unit that requires a system or
an outside node waits for nothing on it. Within a wave, units are in the order
of their dotted names, so the plan is the same for the same graph. The file is
indented by two spaces and ends in a newline:

```json
{
  "forma": "plan",
  "version": 1,
  "graph": "<hash of the graph files>",
  "waves": [
    [
      {
        "unit": "lending.loans",
        "id": "SVC-...",
        "spec": "generated/specs/lending.loans.md",
        "waits": ["catalog.search"],
        "changes": [{"feature": "lending.borrow-a-book", "id": "FEAT-..."}]
      }
    ]
  ]
}
```

`graph` is the hash `forma view` records for the same files. `spec` is relative
to the project folder. `waits` lists the units the unit requires directly, and
`changes` the features that land on it, both in the order of their names and
both `[]` when empty. The plan holds no status: running it is outside the
program.

If the units require each other in a ring, the plan is not written and the
command exits 1, naming the ring (`forma: the units require each other in a
cycle: a -> b -> c -> a`). `forma spec` still works on such a graph, because a
spec needs no order.
