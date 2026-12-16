# The architecture graph

A project can describe its architecture as a graph of nodes written in KDL
version 2: its systems, the components inside them, the features that land on
them, and the decisions, proposals and open questions about them. The `forma`
program reads the graph, checks it and gives each node its ID.

This guide covers what the program does today: `forma lint`, `forma fmt` on a
graph and `forma id`. The intent-map commands in the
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
