# The architecture graph

A project can describe its architecture as a graph of nodes written in KDL
version 2: its systems, the components inside them, the features that land on
them, and the decisions, proposals and open questions about them. The `forma`
program reads the graph, checks it and gives each node its ID.

This guide covers what the program does today: `forma lint` (of a graph and of
a pattern file), `forma fmt` on a graph, `forma id`, the derived SQLite view with `forma view`, `forma query`
and `forma note`, the server of the viewer with `forma serve`, the structure
check, `forma check` with
`graph/placement.kdl`, the eval data file and results file with `forma evals`
and `forma results`, and the level four specs and the build plan with `forma
spec` and `forma plan`, the projections `forma render` and
`forma diagram`, and the two commands for changing a graph, `forma impact`
and `forma record`. These are all of the program's commands.

## The files

A project keeps its graph in a `graph/` folder:

```text
lending-desk/
└── graph/
    ├── atlas.kdl      level one: the systems, the outside nodes, what
    │                  requires what between them, records about the product
    ├── catalog.kdl    the components, features and records of catalog
    ├── lending.kdl    the same for lending
    └── placement.kdl  which files of the project belong to which node
                       (optional; see [Placement](#placement-and-the-structure-check))
```

`atlas.kdl` is required. Every other file but `placement.kdl` is named for a
system, and a system cannot be named `placement`. It is one
graph: a name or an ID is found in any file. A system's file can also hold the
system's own node, as long as the atlas does not.

A file holds only `node` lines. A line commented out with `/-` is ignored.
A working example is in [examples/graph/lending-desk/](../../examples/graph/lending-desk/).
A second, larger one with no code is [examples/graph/game-engine/](../../examples/graph/game-engine/):
a small game engine whose components are fine-grained where the inside matters.

## Node folders and the manifest schema

The graph's next stored form is one folder per node, `graph/<ID>/`, that
holds `node.json` and the files the manifest lists. `forma lint`, `forma fmt`,
`forma id` and `forma record` read a graph folder of node folders (one with no
`atlas.kdl`) as one graph ([below](#names-parents-and-the-product-node)); the
other commands still read the KDL files above, and the folders are not yet the
graph's source for them. The rules for records, parked nodes and staleness are
[written below](#records-status-and-staleness-in-node-folders) and tested
against the folders; the commands that use them move to the folders with the
rest.

The JSON Schemas are in [schema/](../../schema/): `node.schema.json` for a
node or a record, and `pattern.schema.json` for a pattern's `pattern.json`.
Both are version 1, list every key and are embedded in the program, which
checks a manifest against them with the Go standard library only. A manifest
opens with `"forma": "node"` and `"version": 1`; keys are camelCase. A
decision, a proposal and a question each name at least one node in `about`.

An entry of `exposes` lists its terms in `names` (one or more). Terms that
share one promise or budget are one entry. It has at most one `promise` and
one `budget`; a budget is `{"measure", "under"}`. `takes` and `fails` are
lists; `gives` is one string, the operation's one result.

The program ignores every name that starts with a dot, in the graph folder,
in a node's folder and in a pattern's folder: such a file or folder is not
linted and does not make a node stale, so a file that a tool leaves behind,
such as `.DS_Store`, does not fail a folder. A listed file is still checked,
whatever its name. The product node, the one node of kind `product`, may not
have `"status": "parked"` (code `parked-product`); `parked` is the status of
other nodes.

A manifest lists its other files as `{"path", "type"}`, with a type of
`prose`, `example`, `exact-text`, `verdict`, `diagram` or `migration`. The
check reports each problem with the manifest's file and the path of the
field, such as `requires[0].node`, and fails a folder where:

| Code | Means |
|---|---|
| `syntax` | `node.json` is not JSON; the line and column are the error's |
| `duplicate-key` | An object repeats a key, so the file would not mean what it shows |
| `schema` | A field is missing, unknown, of the wrong type or not allowed for the kind |
| `unknown-file-type` | A listed file's type is outside the closed list |
| `unlisted-file` | The folder holds a file the manifest does not list |
| `missing-file` | A listed file is not in the folder |
| `file-outside` | A listed path leaves the folder, goes through a symbolic link, or names the manifest |
| `duplicate-file` | A path is listed twice |
| `folder` | The folder has no manifest, or is not named by the node's ID |
| `parked-product` | The product node has `"status": "parked"` |

### Records, status and staleness in node folders

A decision, a proposal and a question are node folders like the others. A
record's manifest names the nodes it is about by ID in `about` (at least one),
and lists at most one file, of type `prose`, that holds its text. Its `parent`
is the scope it was written in. The schema holds the template of each kind:

| Kind | Status | Needs |
|---|---|---|
| `decision` | `accepted` or `superseded` | `about`; `supersededBy` when superseded, and not otherwise. May have `supersedes` |
| `proposal` | `open`, `accepted` or `rejected` | `about` |
| `question` | `open` or `answered` | `about`, `options` (at least one), `undo` (`cheap`, `costly` or `one-way`). May have one `recommend`, a string |

A decision is replaced by another decision: `supersedes` and `supersededBy`
name one, never the decision itself. A record cites another in `cites`, each
as `{"ref", "superseded"}`; citing a decision that is superseded needs
`"superseded": true` on the cite, or the citation is an `uncited-supersede`
error. A record's status moves only with `forma record`, which writes that one
value in `node.json` and leaves every other byte
([below](#forma-record-dir-ref-status---by-ref)).

Every node but a record may carry `"status": "parked"`. A parked node is left
out of the build plan and of the projections, and it stays in the graph: a
name or an ID ending finds it and every query answers for it. It is no unit,
so the plan has no wave for it, no unit waits on it and a parked feature lands
no change. Parking a node does not park what is under it. The product node may
not be parked.

A node is stale when anything in its folder changes: the manifest or any file
the folder holds, except names that start with a dot. Its full name counts
too, because a unit's spec is named by it. A decision binds the nodes it names
and everything under them, so a decision that is added, changed, superseded or
removed makes stale the units it concerns; a proposal or a question stales
nothing. Parking or unparking a node makes stale the units that require it.
Then every unit that requires a stale unit is stale, through any number of
`requires`. The level four spec of a unit carries the prose file of each
accepted decision that binds it, quoted under Decisions; a superseded decision
is not given, and an open question or proposal is given under Not decided.

### Names, parents and the product node

Folders are flat: a node's parent is the `parent` field of its manifest, an
ID. Every node except the product has a parent, records included. A record's
parent is the scope it was written in, any node that is not a record, and its
`about` list names the nodes it concerns, so a decision under the system
`engine` named `archetype-storage` is `engine.archetype-storage`. Moving a
node under another parent changes that one field and moves no folder.

`name` is a plain label with no dot. The program works out the full dotted
name from the chain of parents, such as `catalog.store.model`, and the product
node adds no segment: a system whose parent is the product is named by its own
name. Renaming a node changes its `name` field and moves no folder; the full
names of the nodes below it follow. Every reference inside a manifest
(`parent`, `requires[].node`, `about`, `supersedes`, `supersededBy`,
`cites[].ref`) is an ID.

The graph has exactly one node of kind `product`, prefix `PROD`: the atlas.
It has no parent, and its prose file is the product's background. A system
takes it as its parent, every other node has one, and a parent is never a
record. On the command line a name is its full dotted name, and a node is
also found by any unique ending of its ID; a text that fits a name and an
ending means the name.

These checks look across the nodes, on top of those above:

| Code | Means |
|---|---|
| `no-product`, `many-products` | The graph has no node of kind `product`, or more than one |
| `unknown-reference` | A reference is the ID of no node of the graph |
| `duplicate-name` | Two nodes have the same full name: two with the same parent, or the product and a child of it that has the product's name; a node whose parent did not link is not checked until the parent is fixed |
| `uncited-supersede` | A record cites a decision that is superseded without `"superseded": true` on the cite |
| `record-template` | A decision is replaced by, or replaces, a node that is not another decision (or itself), or a record lists a second prose file |
| `folder` (on `parent`) | A node other than the product has no parent, a system's parent is not the product, a parent is a record, the parents lead back to the node, or the parent's own folder has problems and is left out of the graph (each of its children is reported, so none is quietly left without a parent) |

The product kind is written in a node folder only: a KDL file that holds a
`product` line is an `unknown-kind` error.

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

### Types and reach

Each argument of `takes`, `gives` and `fails`, and the `type=` of an entity's
field, names a type. A type is one of:

- a neutral type: `text`, `whole`, `number`, `truth` or `bytes`, in lower case;
- `list-of <type>` or `optional <type>`, which can be written one after the
  other (`optional list-of text`);
- a name that some node of the graph exposes, in any file. An entity of a data
  model is a name only when its data model exposes it:
  `exposes "Book" "Copy"`.

Anything else is an `unknown-type` error at that argument. Ranges and sizes are
invariants, not types.

A node written inside another node is seen through its parent's edge. A
`requires` that names such a node is a `nested-reach` error unless the
requiring node is the parent or is inside the parent at any depth (a sibling or
a descendant of a sibling, for instance). A feature's `requires` is checked the
same way. To use what a part offers, a node outside requires the parent, and
the parent exposes it. A top-level node of a system's file is not inside the
system by this rule: only a `node` written inside another `node` is.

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

A record's status is moved with `forma record`, not by hand
([below](#changing-a-graph)).

A record that lacks what its kind needs is a `record-template` error. A
record cites another with `cites "<ref>"`. To cite a superseded decision it
must write `cites "<ref>" superseded=#true`, or the citation is an
`uncited-supersede` error.

## IDs

Every node has an ID: its prefix, a hyphen and a version 7 UUID (RFC 9562) in
lowercase, such as `ADR-01a27f55-3574-7406-b795-240fc5787d24`. Only the
program mints one. IDs minted in turn sort by the time they were minted. The
short form is the prefix and the last eight characters, `ADR-c5787d24`.

An ID does not change when a node moves or is renamed. The prefixes are
`PROD` (the product node), `FEAT`, `SYS`, `SVC`, `LIB`, `DM`, `CLI`, `OUT`,
`ADR`, `PROP` and `Q`. In a node folder the folder is named by the ID.

## `forma lint [dir | pattern-file]`

`dir` is the project folder, or the `graph/` folder itself; it defaults to the
current folder. A graph folder with no `atlas.kdl` and node folders in it is
linted as node folders: the
[checks of a folder](#node-folders-and-the-manifest-schema) and the checks
across nodes; the table below is for the KDL form. A path to a file is checked
as a [pattern file](#pattern-files) instead. Lint prints every problem as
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
| `unknown-system-file` | A file in the graph folder, other than `atlas.kdl` and `placement.kdl`, is named for no system |
| `reserved-name` | A system is named `placement` |
| `unknown-language`, `bad-path`, `duplicate-placement`, `duplicate-path` | In `placement.kdl`: a language outside the five; a path that is empty, absolute or leaves the project folder; a node placed twice; two nodes with the same path (see [Placement](#placement-and-the-structure-check)) |
| `wrong-kind` | `supersedes` or `superseded-by` names a node that is not a decision; `requires` names a node that is not an architecture or outside node |
| `unknown-type` | A `takes`, `gives` or `fails` argument, or a field's `type=`, is not a neutral type, a name some node exposes, or `list-of` or `optional` followed by one of those |
| `nested-reach` | A `requires` names a node written inside another node, from a node that is not inside that parent |
| `record-template` | A record lacks what its kind needs |
| `uncited-supersede` | A record cites a superseded decision without `superseded=#true` |

Warnings never fail the graph:

| Code | Means |
|---|---|
| `no-evals` | A node other than a record or an outside node has no `accept`, `invariant`, `budget` or `promise` |
| `no-contract` | A `requires` has no `uses` |
| `unexposed` | A `uses` names something the required node does not expose |
| `no-pattern` | An architecture node other than a system or an outside node has no `pattern` |
| `no-placement` | The graph has a `placement.kdl`, and an architecture node other than a system or an outside node has no `place` line in it |

### Pattern files

A pattern says what a good node of one kind looks like. It is a KDL file of its
own, kept outside `graph/` (a `.kdl` file in the graph folder is read as part
of the graph), with the source files of its examples beside it. `forma lint
<file>` checks it, prints its problems as it does for a graph, and exits as it
does. It never builds the examples: that belongs to whoever keeps the library of
patterns. Pinning a project to a revision of such a library is not built.

```kdl
pattern "bounded-lookup" version="1" {
    purpose "A library that finds records by a text query and says how many it may return."
    kind "library"
    skeleton """
        exposes one lookup operation that takes the query and a limit
        gives a list of the records found, never more than the limit
        """
    rule "The operation takes a limit and never returns more records than it."
    rule "An empty query fails with a named error."
    class "budget"
    from "lookup.Find @ 4c1e9b2"
    good "good/lookup.go"
    bad "bad/lookup.go"
}
```

The file holds one `pattern` line, with its name as the argument and
`version=`, and these lines inside it:

| Line | Needed | Holds |
|---|---|---|
| `purpose` | Yes | What a node of this kind is for |
| `kind` | Yes | The kind of node it applies to: any kind but a record |
| `skeleton` | Yes | The outline of a node that follows it |
| `rule` | Yes, one or more | What a node that follows it must meet |
| `good`, `bad` | Yes | The path of a good example and of a bad one, relative to the pattern file's folder and inside it |
| `class` | No | The starting disposability class of such a node: `burn`, `budget` or `migrate` |
| `flagged` | No | `#true` when such a node starts flagged |
| `from` | No | Where the pattern came from, as on a node |

[examples/patterns/](../../examples/patterns/) holds a complete one. The errors:

| Code | Means |
|---|---|
| `syntax` | The file is not KDL version 2 |
| `no-pattern-line`, `duplicate-pattern`, `unknown-line` | The file has no `pattern` line, has two, or holds a line that is not one; or the pattern holds a line it does not take |
| `missing-name`, `missing-version` | The pattern has no name, or no `version=`, or either is empty |
| `missing-purpose`, `missing-kind`, `missing-skeleton`, `missing-rule`, `missing-good`, `missing-bad` | A required line is missing |
| `duplicate-line` | A line that may be written once is written twice |
| `unknown-property`, `bad-value` | A property the line does not take; a value of the wrong type or empty, a `class` outside the three, a `flagged` that is not a boolean |
| `unknown-kind` | `kind` is not a kind a pattern applies to |
| `missing-example` | An example's path names no file beside the pattern file |
| `example-outside` | An example's path is absolute or leaves the pattern file's folder |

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

On a graph of node folders, `forma fmt` gives every manifest that has no
`id` one, minted for its kind and written as one more key after `version`,
and names the folder by it: `graph/draft/` becomes `graph/<ID>/`. It changes
nothing else, not another byte of the manifest, and leaves a node that has an
ID alone, whatever its folder is called (`forma lint` reports that). A
manifest with no known kind is reported and gets no ID. It prints the manifest's
old path, the ID and the new folder; `--check` writes and renames nothing and
exits 1 if a folder would change. Names that start with a dot are not looked
at.

When a graph or a KDL file has problems, `forma fmt` reports them, goes on
to the other graphs and files and exits 1 at the end.

On a file or folder of the KDL form, `forma fmt` gives every node that has no ID
a freshly minted one, written after the node's other properties, and prints
each ID it assigned. It keeps the rest of the file as it was, including
comments, spacing and lines commented out. A node with an unknown kind gets no
ID. `--check` writes nothing and exits 1 if a file would change. Run `forma
fmt` before `forma lint` on a graph that was just written.

`forma fmt` treats a file as part of a graph when it sits in a folder that
holds a graph's `atlas.kdl` (one that does not open with an `atlas` line, the
older form), or when every line outside comments is a `node`; any other file
is left as it is. In a graph folder a line that is not a
`node`, such as the typo `nod "b"`, is left as it is, and `forma lint`
reports it. `placement.kdl` has no `node` lines: `forma fmt` leaves it as it is.
A file in a graph folder that does not parse stops the run with exit 1; a
file outside a graph folder that does not parse is left as it is.

## `forma id [dir] <ending>`

Prints the node whose full ID ends with the text, in any case and with or
without the prefix, on one line: its ID, kind, dotted name and `file:line`
(for a node folder, the path of its manifest), separated by tabs. When no node or several nodes fit, it prints the
candidates on the error stream and exits 1.

## Placement and the structure check

The graph says which node may use which: the `requires` lines are its edges.
The structure check reads the project's code and fails an import the edges do
not allow. It needs to know which files belong to which node, and that is
written in `graph/placement.kdl`, apart from the nodes, so that no node carries
a path.

### `placement.kdl`

One `place` line for each node that has code:

```kdl
place "catalog.search" "src/catalog/search/" language="go"
place "catalog.search.ranking" "src/catalog/search/ranking/" language="go"
place "lending.desk" "src/lending/desk/" language="go"
place "web.page" "src/web/page.ts" language="ts"
```

- The first argument is a reference to the node, as in
  [References](#references): a dotted name or a unique ending of an ID.
- The second is the path, relative to the project folder (the folder that holds
  `graph/`), written with `/`. A path that ends in `/` or has no extension is a
  folder and holds every file below it; any other path is one file.
- `language` is `go`, `c`, `cpp`, `ts` or `js`. It chooses the reader that
  finds the imports: one for C and C++ (quoted includes and named modules), one
  for TypeScript and JavaScript (relative imports) and one for Go (import paths
  under the module of `go.mod`). A file is read by the reader its extension
  names. Go imports are resolved with the nearest `go.mod` in the folder the
  check reads (`--code`, below) or in the folders above it up to the project
  folder; without one, no Go import is resolved and the check prints a
  warning. A Go import names a package, which is a folder, so a Go node is
  placed on a package folder: a Go `place` line whose path is a file
  (`src/lending/desk/main.go`) is an error, `bad-path`. Other languages may
  place a node on one file.
- A file belongs to the node whose placed path is the longest prefix that holds
  it, so a nested node's folder inside its parent's folder belongs to the
  nested node, and a TypeScript, JavaScript, C or C++ file can be placed apart
  from its folder. A file that no path holds belongs to no node.

`forma lint` checks the file together with the graph and prints its problems
in the same form. These are errors: a line that is not `place`, a `place` that
does not have a node, a path and `language=`, a property other than
`language` (`unknown-child`, `bad-value`, `unknown-property`); a reference that
names no node or several (`unknown-reference`); a node that is not an
architecture node, or is an `outside` node, whose code is not the project's
(`wrong-kind`); a language outside the five (`unknown-language`); a bad path
(`bad-path`; for Go, also a path that is a file); a node placed twice (`duplicate-placement`); two nodes with the
same path (`duplicate-path`); and a file that is not KDL version 2
(`syntax`). A node or a path is a duplicate of an earlier line even when that
line has another error. The lint does not check that a placed path exists. A
system may be placed like any node, and the longest path still decides. When the
file exists, an architecture node other than a system or an outside node that
has no `place` line gets the warning `no-placement`, which never fails.

### `forma check [dir] [--code <folder>] [--json]`

`forma check` runs the structure check on the folder `dir` (default: the
current folder), which must hold `graph/atlas.kdl`; with any other folder it
exits 2. The check loads the graph and
`placement.kdl`, reads the imports of the files under `--code` (default:
`dir`) and reports one finding for each import that crosses from one node into
another the graph does not allow. The placed paths are always relative to the
project folder, `dir`: `--code` only chooses which part of the project is read,
and must lie inside it. With `--code dir/src`, the file `dir/src/a/b.go` is
the path `src/a/b.go`, and Go imports are resolved with `dir/src/go.mod`, or
with the nearest `go.mod` above it, up to `dir`. An import that leaves the
folder `--code` names but stays in the project is checked too. `dir` may also
be the graph folder itself (a folder called `graph` that holds `atlas.kdl`):
the project is then its parent. The
command warns on the error stream when no file under `--code` belongs to a
node, which means `--code` is aimed at the wrong folder, and when a Go node is
placed and the folder has no `go.mod`. A finding names the file as `--code`
and the path inside it give it, so a run from the project folder with the
defaults prints paths relative to the project folder:

```text
src/catalog/model/model.go:3:8: error: catalog.model imports lending.loans without a requires path [undeclared-import]
1 finding in 5 files
```

The position is that of the import in the importing file. The command exits 1
if there is any finding, 0 if there is none, and 2 for bad usage, a missing
`graph/placement.kdl` or a file it cannot read. If the graph or
`placement.kdl` has an error, the check prints it, checks nothing and exits 1:
run `forma lint`. With `--json` it writes one document on the output,
`{"problems": [...], "findings": [...]}`, each entry with `file`, `line`,
`column`, `code` and `message`; `problems` holds the errors of the graph and
`placement.kdl` that stopped the check (and `findings` is then empty), and it
is empty when the check ran.

Code in node A may import code in node B when:

1. A and B are the same node; or
2. B is nested inside A (at any depth), or is one of the nodes of A when A is a
   system; or
3. a chain of one or more `requires` edges leads from A, or from a node A is
   part of, to B or to a node B is part of. The chain may pass through any
   nodes, so `a requires b` and `b requires c` allow `a` to import `c`; the
   edges run one way, so `b` may not import `a`. A node is part of the node it
   is nested in and of its system, so a nested node has the `requires` lines
   of the node around it, and a node in a system has the system's.

Anything else is a finding. A node does not import the node it is nested in,
and two nodes of one system do not import each other, unless a `requires`
says so. Only the edges are read: `uses` lines and what a node `exposes` are
not checked against the import. An import is not checked when the importing
file or the file it reaches belongs to no node, when it leaves the tree
(another module, the standard library, a package), and, for Go, when the file
is a `_test.go` file. An outside node is not code, so a `requires` of one never
makes an import legal.

The [example](../../examples/graph/lending-desk/) has a `placement.kdl` and a
small Go source tree under `src/`; `forma check examples/graph/lending-desk`
passes, and an import from `src/catalog/model/` into `src/lending/loans/` makes
it fail.

## The view and the notes

The program keeps two SQLite files in a `.forma/` folder in the project folder,
beside `graph/`. SQLite is part of the `forma` program: nothing is installed
and no C compiler is used. Both files are local to one checkout, so **ignore
the folder in git**: add `.forma/` to the project's `.gitignore`. The program
never edits `.gitignore`.

| File | Holds | Derived from the graph |
|---|---|---|
| `.forma/view.sqlite` | The nodes, edges, exposed names, evals, gaps and shape rows of the graph, and the results a runner reported | Yes. Delete it and it is built again from the graph and `results.json` |
| `.forma/results.json` | A copy of the last results file loaded with `forma results` | No. It is what a rebuild loads again; see [Evals and results](#evals-and-results) |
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

The view holds what the `.kdl` files say and, once `forma results` has loaded
one, the results of a runner (kept in `.forma/results.json`, which a rebuild
reads). Building it again from the same files gives the same answers to the
same queries, byte for byte, wherever the folder is. The view records a hash of
the files it was built from (their names relative to the graph folder and
their bytes) and the version of its own tables.

| Table | One row for |
|---|---|
| `nodes` | A node: full and short ID, kind, dotted name, parent, system, file, line, intent, audience, class, state, flagged, pattern and its version, status and undo of a record, and the time in its ID |
| `edges` | A `requires` (with its `uses`), `about`, `supersedes`, `superseded-by` or `cites` line, per target |
| `exposes` | A name a node exposes, with its promises, budgets, `takes`, `gives` and `fails` |
| `evals` | An `accept`, `invariant`, `promise`, `budget` or `contract` |
| `results` | The status a runner reported for an eval |
| `gaps` | A warning of `forma lint` |
| `shape` | A finding about the shape of the whole graph: an orphan, an unlanded feature, a cross-system requirement or a hub |
| `meta` | The graph hash, the schema version, and the graph hash and runner of the loaded results |

A node's *parent* is the node it is nested in or, for a node at the top of a
system's file, the system. Its *system* is the system whose file or name it
sits under; a node in the atlas that is not a system has none. A file is
written relative to the graph folder, with slashes.

An eval has its own ID: the node's full ID, the kind and a count of that kind
in the node, in file order, such as `FEAT-01a27f54-...:accept:1`. The ID holds
while the node's lines do not move. A `promise` or `budget` is one eval of its
`exposes` line, and its subject lists the names that line exposes. A
`contract` hangs off an edge: for each node a node requires with at least one
`uses` line there is one, carried by the requiring node, with the ID of the
requiring node, `:contract:` and the ID of the required node; its subject lists
the names used, and the lines of the same target share one. Every eval has the
status `unknown` until a results file is loaded.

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
| `evals <ending>` | The checks of one node in file order, its contracts last: ID, kind, text, subject, `under` of a budget, the given, when and then of an accept (or the provider and what it exposes, of a contract), file, line, `status`, `stale` and the runner's `result` (its `detail` and a budget's `measured`) when it gave any |
| `status [ending]` | The roll-up of a node's evals: `fail` when any failed, `pass` when it has evals and every one passed, `unknown` otherwise, with the `total` and the `counts` of `pass`, `fail`, `skip`, `stale` and `unknown`, and `stale_fail`: how many of the stale results had status `fail` (they are counted in `stale` too, so `stale_fail` is not added to the `total`; a stale result is neither `pass` nor `fail`, so a node with only stale results is not `fail`). With no ending, every node, in file order, as `nodes` |
| `queue [system]` | Open questions and open proposals, oldest first by the time in their IDs. With a system, those in its files or about a node of it |
| `gaps` | The warnings of `forma lint` as rows: file, line, column, code and message |
| `shape` | The whole graph's shape as rows, in the same format as `gaps` under the key `shape`: the codes `orphan`, `unlanded`, `cross-system` and `hub` (see below) |

`shape` finds what only the whole graph shows. A row is placed at the node it is
about, and its message names the node in quotes:

| Code | A row when |
|---|---|
| `orphan` | An architecture node that no node requires, so no feature lands on it. A system, an outside node, a `command-line` (an entry point, which nothing is meant to require) and a node written inside another component (reached through its parent) are not reported |
| `unlanded` | A feature that requires nothing |
| `cross-system` | A node of the graph, other than a feature, that requires a node of another system and not that system's own node: it reaches past the system's exposed edge. One row for each such `requires`. A feature may land on a component of any system and is not reported |
| `hub` | An architecture node, other than an outside node, that more than 5 other architecture nodes require (the threshold is `HubThreshold` in `internal/store/shape.go`). Features do not count: they say what a node is for, not what couples to it |

A graph with none of these gives `{"shape": []}`. The rows are rebuilt with the
view, so they always describe the graph in the files.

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

## Views and diagrams

Everything a person reads about the graph is a projection of it: written by
the program, never by hand. A wrong projection is fixed in the graph and
generated again. Both commands read the `.kdl` files, not the view, so they
need no `.forma/` folder, and both refuse a graph with lint errors as `forma
view` does: they print the problems on the error stream, write nothing and
exit 1. They exit 2 if they cannot find or read the graph, name no such view
or node, or cannot write the file.

### `forma render [dir] <view>`

Writes one quick view as a document in `generated/` in the project folder,
beside `graph/` (the project folder is found as for `forma view`). Unlike
`.forma/`, `generated/` is meant to be committed: it is what a reader opens.
The only view so far is `product`, which writes `generated/product.md`.
It has no preamble drawn from the atlas yet: `atlas.kdl` holds only node lines,
so there is nowhere in it to write one, and where such a preamble would live is
an open question about the format.

The product view reads as a PRD. It holds every feature whose audience is
`product` and no feature whose audience is `internal`, and it names no
component. For each system that has product features it writes the system's
name and intent, then each of its features in the order of the graph: its name,
its intent, a short ID for reference, and its `accept` lines with their
`given`, `when` and `then`. A feature belongs to the system its dotted name
begins with; those that belong to none come last, under "Across the product".
Under a feature, a proposal or question that is still `open` and is `about` it
is listed as not decided, with a question's options and recommendation. A
record about anything else, and one that is decided, is left out.

The same graph gives the same bytes, in any folder. The file is written
whole or not at all, and a render that would not change it leaves it alone and
says it is up to date.

### `forma diagram [dir] <node>`

When the folder holds an architecture graph, `forma diagram` draws one opened
node as a Mermaid flowchart (`flowchart LR`) and prints it, or writes it to the
file named by `--out`. The folder defaults to the current one; the node is a
dotted name or any unique ending of an ID, as in [References](#references).
With no node, or the node `atlas`, `forma diagram` draws the atlas: the top
level, the systems and the outside nodes. The first argument is a folder only
if it holds `graph/atlas.kdl` or is a graph folder; otherwise it is a node, even
where a file or folder of that name exists. A folder that holds no graph is
a usage error.

The node is drawn as a box that holds the nodes nested in it (for a system, the
components in its file), with the `requires` edges among them. Around the box
are the nodes it requires and the nodes that require it, each as a dashed
rounded box, whatever their depth. An edge is labelled with the names it uses
that the required node exposes, and with nothing else, so a name that is not
exposed is not shown. A node with nothing nested in it is one box with its
neighbours. Features and records are not drawn in a diagram: they are in the
views and in `forma query`. A diagram is of one level and never the whole
graph.

The output is valid for GitHub, which draws a `mermaid` code block: every
identifier is made of letters, digits and underscores, every label is quoted,
and a quote, bracket, parenthesis, pipe, angle bracket, `#`, `%` or `&` in a name
is written as the Mermaid entity for it. Put the output in a fence:

````
```mermaid
flowchart LR
...
```
````

[graph-diagram-example.md](graph-diagram-example.md) holds the diagram of the
lending system of `examples/graph/lending-desk`. Open it on GitHub to see that
it draws; a test keeps it equal to what the command writes.

## Serving the viewer

### `forma serve [dir] [--port N] [--page <folder>]`

Serves one project's graph to a page in a browser on the same machine. The
program does the work: the page asks it, over HTTP, the questions `forma query`
answers and the notes `forma note` keeps, and draws what comes back.

```
forma serve examples/graph/lending-desk --page viewer/dist
forma: serving at http://127.0.0.1:7457/ (Ctrl-C stops it)
```

The page in `viewer/` is the one to give it: `make serve DIR=<project folder>`
builds it into `viewer/dist` (Node is needed) and runs the command above. The
page asks for `api/graph` beside itself and draws the architecture graph from
that answer and from the queries and notes routes below; where there is no such
route it shows a short message that says there is no program to ask. A node that has a failing or stale
node nested in it wears a ring or a badge for it, besides its own colour. A
stale result that was a fail is not hidden: the node stays amber and wears a
red "failed before" mark, and a node with such a node inside it reads "stale
fail inside". Its
quick views are `all` (the default), `product`, `architecture` and
`decisions`; the decisions view draws what each record is about as faded
context. It holds no logic about graphs, with one known gap the viewer's README
names. It does not show a proposed change as a diff, because the server has no route that
answers one. See [the viewer's README](../../viewer/README.md).

| Flag | Meaning |
|---|---|
| `--port N` | The port. Default 7457. `0` lets the system pick one; the address printed is the one to open |
| `--page <folder>` | A folder of a built page to serve at `/`. With none, `/` is a short note that says how to give one. The folder must exist |
| `--host <address>` | Only `127.0.0.1`, the default, is accepted; the server listens nowhere else, and any other value exits 2 |

The server listens on `127.0.0.1` and answers requests for this machine only:
a request whose `Host` header is not `localhost` or a loopback address is
refused with 403, so a page of another site that is pointed at the address by a
name of its own cannot read it. It keeps running until stopped. The graph is
read again on every request: the server builds the view when there is none or a
graph file has changed since it was built, as `forma query` does, so a page
that asks again after an edit sees the edit. It exits 2 if it cannot find the
graph, the page folder or the port.

Every answer carries `Cache-Control: no-store`. Every answer of the API is
JSON (`Content-Type: application/json; charset=utf-8`, two-space indent, a
newline at the end) and an error is `{"error": "<text>"}`.

| Route | Answers |
|---|---|
| `GET /api/graph` | The graph as one document, below |
| `GET /api/query/<name>?ref=<ending>` | What `forma query <name>` prints, byte for byte, because both call the same code. The arguments of the query are `ref`, given as many times as the query takes them (`/api/query/status`, `/api/query/node?ref=lending.loans`). Any other parameter is a 400 |
| `GET /api/notes` | Every note, or with `?node=<ref>` those of one node: what `forma note export` prints |
| `POST /api/notes` | Writes a note, below |
| `GET /`, `GET /<file>` | The page folder's files; a folder stands for its `index.html` |

| Status | When |
|---|---|
| 200, 201 | The answer; 201 for a note written |
| 400 | A `ref` that names no node or more than one, the wrong number of arguments, a query on a node of the wrong kind, a parameter that does not exist, a body that is not a note, a note with no text |
| 403 | A `Host` that is not this machine; a write from another origin; a `..` in a file's path, or a file that a link leads out of the page folder |
| 404 | A query that does not exist, a route that does not exist, a file that is not in the page folder |
| 405 | A method the route does not take; the `Allow` header lists those it does |
| 409 | The graph has lint errors, so there is nothing to answer from (the routes of `/api/notes` still answer, see below). The body is `{"error", "errors", "warnings", "problems"}` and each problem is `{"file", "line", "col", "severity", "code", "message"}`, with the file relative to the graph folder, the problems `forma lint` would print. The server keeps running and answers again as soon as the graph is fixed |
| 413 | A note body over 1 MiB |
| 415 | A write whose content type is not `application/json` |
| 500 | A database or file that cannot be read or written |

#### `GET /api/graph`

Everything a page needs to draw one level of the graph without asking again,
in a versioned document: `forma` is `graph-view` and `version` is `1`. The
format is a draft, and the version stays at 1 until it is first released.
`hash` and the nodes and edges are of one reading of the graph, and the
view the evals' roll-up comes from was built from that reading.

| Field | Holds |
|---|---|
| `hash` | The hash of the graph files the answer is of, as the view records it |
| `nodes` | Every node, in file order: `id`, `short`, `name` (the dotted name), `kind`, `parent` (an ID, or `""`), `system` (a name, or `""`), `level`, `depth`, `audience` (of a feature), `class`, `state`, `status` (of a record), `flagged`, `evals` and, on a node with nodes nested in it, `inside` |
| `nodes[].level` | The level the node sits on: the atlas is level 1, a system level 2, the components in a system level 3. So 1 for an outside node and a record in the atlas, 2 for a system, 3 for a component of a system however deeply it is nested. A record inside a system or a component sits on the level of its parent. Level 4, the spec of a component, is written by the program and is not a node. A feature is not on a level, so its `level` is `null` |
| `nodes[].depth` | The number of nodes from the top of the graph to it, itself included: 1 for a system, an outside node and a record in the atlas, 2 for a component directly in a system, 3 for one nested in that, and so on. `null` for a feature |
| `nodes[].evals` | The roll-up of `forma query status`: `status` (`pass`, `fail` or `unknown`), `total` and `counts` of `pass`, `fail`, `skip`, `stale`, `stale_fail` (the stale results that said `fail`, also counted in `stale`) and `unknown` |
| `nodes[].inside` | What is inside the node, on a node that has nested nodes only and left out on every other: a system's components are inside the system, nested components inside their parent, at any depth. Features and records are not inside anything. `status` is the roll-up rule applied to the evals of all the descendants together: `fail` if any fails, else `stale` if any result is stale, else `pass` if there are evals and all pass, else `unknown`. `counts` (`pass`, `fail`, `skip`, `stale`, `stale_fail`, `unknown`) sums the evals of the descendants, not the node's own. `failing` and `stale` are the dotted names of the descendants whose own roll-up is fail or stale, in graph order (a descendant that is both is listed under `failing` only), `[]` when none. `stale_failing` is the dotted names of the descendants whose `stale_fail` is above 0, in graph order, whatever their own roll-up (so a name can be in `stale_failing` and in `failing` or `stale`), `[]` when none. The node's own `evals` and its colour do not change. Added to version 1 while it is a draft |
| `edges` | Every reference, in file order: `from` and `to` (IDs), `kind` (`requires`, `about`, `supersedes`, `superseded-by` or `cites`), `uses` (a `requires` edge's names, each `{name, access}`) and `superseded` (of a `cites` edge that says so) |

A node's `audience`, `class`, `state`, `status` and `inside`, and an edge's
`uses` and `superseded`, are left out when empty; every other field is always there.
`viewer/testdata/lending-desk.graph-view.json`
is this answer for the lending desk example with a runner's results loaded;
`go test ./internal/cli -run TestServeGraphFixture -update` rewrites it, and the
test fails when it is not what the server answers. The answers of the queries
the page asks are kept the same way in `viewer/testdata/lending-desk.queries.json`
(`TestServeQueryFixture`).

#### `POST /api/notes`

Writes a note, the same as `forma note add`. The body is
`{"node": "<ref>", "text": "<text>"}`, with the node named as a query names
it. The answer is 201 and the note, `{id, node, text, at, orphaned}`. This is
the only route that writes anything. A `POST` whose content type is not
`application/json` is refused with 415, and one from another origin with 403;
neither writes anything.

A write needs both of these, so that a page of another site cannot make one:

- the content type `application/json`, which a form on another site cannot
  send without the browser asking this server first, and which it does not
  answer;
- an `Origin` header that is absent (a script or `curl` sends none) or is this
  server's own, `http://<the Host of the request>`; any other, including
  `null`, is refused with 403 and writes nothing.

The server sends no CORS header, so a page of another site cannot read an
answer either.

With lint errors in the graph, `/api/notes` keeps working, as `forma note`
does, where `/api/graph` and `/api/query` answer 409: a note is
written on a node that can still be named, and the notes are listed as they are
stored, not checked against the graph. Without errors, listing flags the notes
of nodes that left the graph as `orphaned`, as `forma note list` does.

## Evals and results

Forma does not run evals. It writes them to a file, a workflow runner outside
Forma runs them, and the runner writes a results file that Forma loads. Both
files are JSON, name their own kind and version, and name the graph they are
of, so any runner that can read the first and write the second works with
Forma. Forma writes only the eval data file, and its own normalised copy of
the results file (`.forma/results.json`); both have two-space indent and a
newline at the end, and the same graph gives the same bytes of the eval data
file. The runner writes the results file it hands to Forma in whatever
formatting it likes.

### `forma evals [dir]`

Writes `generated/evals.json` in the project folder (beside `graph/`),
replacing the old file, and prints how many evals it holds. It refuses a graph
with lint errors as `forma view` does: it prints the problems, writes nothing
and exits 1. It exits 2 if it cannot find the graph or write the file. The
file is generated: a runner reads it and nobody edits it.

```json
{
  "forma": "evals",
  "version": 1,
  "graph": "<hash of the graph files>",
  "evals": [
    {
      "id": "<node ID>:accept:1",
      "node": "<full ID of the node>",
      "name": "<its dotted name>",
      "kind": "accept",
      "text": "A member who borrows a held book sees its due date.",
      "given": ["a book with one free copy"],
      "when": ["a member borrows it"],
      "then": ["the loan has a due date"],
      "lands": ["<full IDs of the nodes the feature requires>"]
    }
  ]
}
```

The evals come in the order of the view: the nodes in file order, then each
node's evals as its lines state them, its contracts last. Fields by kind:

| Kind | Fields besides `id`, `node`, `name`, `kind` and `text` |
|---|---|
| `accept` | `given`, `when` and `then` (each present when the accept has such lines). On a feature also `lands`: the full IDs of the nodes it requires |
| `invariant` | none |
| `promise` | `subject`: the names the `exposes` line exposes |
| `budget` | `subject`, and `under`: the limit, as written. `text` says what is measured |
| `contract` | `provider` and `provider_name`: the node required, by full ID and name; `uses`: the names used, each `{"name", "access"}` with `access` only when the line has one; `exposes`: what the provider says of each of those names it exposes, as `{"name", "takes", "gives", "fails", "promises", "budgets"}`. A runner checks that the requiring node touches nothing beyond `uses` and that the provider keeps its promises |

The `id` is the one the view uses, so a result names an eval the same way in
both. A runner must not make up IDs.

### `forma results [dir] <file>`

Loads a results file into the project, so that `forma query evals` and
`forma query status` answer with it:

```json
{
  "forma": "results",
  "version": 1,
  "graph": "<the graph hash of the evals file the runner ran>",
  "runner": "<free text: who ran them>",
  "results": [
    {"id": "<eval id>", "status": "pass"},
    {"id": "<eval id>", "status": "fail", "detail": "the call returned before the entry was written"},
    {"id": "<eval id>", "status": "pass", "measured": "14ms"},
    {"id": "<eval id>", "status": "skip"}
  ]
}
```

| Field | Rule |
|---|---|
| `forma`, `version` | `"results"` and `1`. Another value is an error |
| `graph` | Required: copy the `graph` of the eval data file that was run |
| `runner` | Free text, kept and not interpreted |
| `results[].id` | An eval ID of the eval data file. Each ID appears once |
| `results[].status` | `pass`, `fail` or `skip`. An eval the runner did not report on stays `unknown` |
| `results[].detail` | Optional text, such as why it failed |
| `results[].measured` | Optional, for a budget: what was measured |

A runner may add fields of its own; Forma ignores them.

- **A bad file loads nothing.** A file that is not JSON, names another kind or
  version, lacks `graph`, has an ID twice or a status outside the set is
  reported, one line per problem as `file: error: message [bad-results]`, and
  the program exits 1.
- **An ID that is no eval of the graph** is reported as a warning
  (`[unknown-eval]`) and ignored. When every ID is unknown, nothing is loaded
  and the program exits 1.
- **A file of another graph** (its `graph` is not the hash of the graph files
  now) loads, a warning says so, and each of its results is `stale` in
  `evals` and counted as `stale`, not as its status, in `status` and `node`.
  A stale result never makes a node pass, and one whose status was `fail` is
  also counted in `stale_fail`, so a failure is not lost when the graph
  changes; it still does not make the node `fail`. The same happens when the graph
  changes after the results were loaded: `stale` is decided when a query runs.
- **A load replaces the last.** The results of an earlier file are dropped.
- **A graph with lint errors** loads nothing, as for `forma view`.

The program keeps the file it loaded, normalised, as `.forma/results.json`,
and every rebuild of the view (`forma view`, or a query that finds the view
stale) loads it again, so the answers about status do not change when the view
is deleted and built again. The load builds the view first and writes the
copy only after the view is in place, so a load that fails changes nothing. If
the copy is damaged, a rebuild prints a warning that names the file and the
problem, builds the view without results (every eval is `unknown`) and leaves
the damaged file in place; load a results file to replace it.

A node is done when its evals pass: `forma query status <node>` is `pass` only
when it has evals and every one passed and is current. A `skip` is not a pass.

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
| Evals | The eval rows of the node by their IDs (invariants, promises, budgets, accept lines and contracts), then the accept lines of each feature that lands on it, attributed to the feature. A feature's invariants are not the unit's evals |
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

## Changing a graph

Two commands help with a change to the graph files. Neither calls a model or
runs another program, and neither writes anything under `generated/` or
`.forma/`.

### `forma impact [dir] <base> [--json]`

Compares the graph of the project (`dir`, or the current folder) with the graph
of `base`, a folder laid out as a project folder is (a `graph/` folder, or a
folder that holds `atlas.kdl`), and reports what the difference touches. The
command does not take a git ref: to compare with an earlier commit, put that
commit's graph files in a folder first (`git worktree add` or `git archive`
do). It reads both graphs, refuses one with lint errors as `forma view` does
(the problems on the error stream, exit 1, naming which graph it is) and exits
2 if either folder has no graph. It also exits 1, printing the clash and "the
impact is not reported", when two units in either graph have names that are
equal ignoring case. Otherwise it exits 0, whether or not the graphs differ.

The report lists, each sorted so that the same two graphs give the same text:

- **Nodes added, removed and changed**, by ID, kind and dotted name. Nodes are
  matched by ID. A node is changed when its own content differs: its name, its
  kind, its properties and every line inside it except the nodes nested in it,
  which are nodes of their own. That includes its records' status and its
  accept lines. The order of properties, comments and spacing do not count.
- **Units gone stale** (see [Units](#units)). A unit goes stale when it is
  added, removed or changed, when a feature that lands on it is, or when a
  node nested in it that is neither a unit nor a record is. Every unit that
  requires a stale unit then goes stale too, through however many `requires`
  lines, the same lines `forma plan` orders the build by. A decision, a
  proposal or a question is not built, so a change to one makes no unit stale.
  A unit that is removed is listed under the nodes, not as stale, because there
  is nothing left to rebuild.
- **Evals to redo**, by the IDs `forma evals` gives them: the evals of a stale
  unit (its own, and the accept lines of the features that land on it, as its
  spec lists them), the evals only the current graph has, those only the base
  has, and those in both whose content differs. Each carries why: `unit`,
  `added`, `removed` or `changed`.

```
nodes added (0)
nodes removed (0)
nodes changed (1)
  LIB-01a2...  library  engine.math.vector
units gone stale (2)
  LIB-01a2...  engine.math
  LIB-01a2...  engine.math.vector
evals to redo (3)
  LIB-01a2...:accept:1  unit
  ...
```

With `--json` the report is one document, indented by two spaces, whose lists
are always present:

```json
{
  "forma": "impact",
  "version": 1,
  "nodes": {
    "added": [],
    "removed": [],
    "changed": [{"id": "LIB-...", "kind": "library", "name": "engine.math.vector"}]
  },
  "units": [{"id": "LIB-...", "name": "engine.math"}],
  "evals": [{"id": "LIB-...:accept:1", "why": "unit"}]
}
```

### `forma record [dir] <ref> <status> [--by <ref>]`

Moves a record to another status by rewriting its `status` in the file that
holds it. `ref` is a name or an ID ending, as `forma id` takes. The moves are
the only ones the program makes, and any other is refused:

| Kind | Moves |
|---|---|
| `question` | `open` to `answered` |
| `proposal` | `open` to `accepted` or `rejected` |
| `decision` | `accepted` to `superseded` |

It refuses a node that is not a record, a status the record's kind does not
take from its present status, and a graph with lint errors. A refusal prints
the reason on the error stream, exits 1 and leaves every file as it was.

In a graph of node folders the program rewrites `status` in the record's
`node.json`, and for a decision moved with `--by` writes `supersededBy` with
the ID of the decision that replaces it, right after `about`; the other bytes
of the manifest stay. Records that cite the decision say so with
`"superseded": true` on the cite, or the move is refused and nothing changes.

Every other byte of the file stays as it was: the status is the one value
rewritten, and it is written in quotes. After the write the program reads the
graph again, and if the move left it with errors it puts the old file back and
says so. It does not commit: the person commits.

A decision that becomes `superseded` needs a `superseded-by` line, which lint
requires. `--by <ref>` names the decision that replaces it, and the program
adds `superseded-by "<its name>"` after the decision's last `about` line.
Records that cite the decision must say so (`cites "<ref>" superseded=#true`,
see [Records](#records)); give them that first, or the move is refused with
the `uncited-supersede` errors and nothing changes.

```
$ forma record engine.table-allocator answered
engine.table-allocator: open -> answered (graph/engine.kdl)
```

## Skills that change a graph

The plugin has five skills that write the files above, so that nobody has to
write KDL by hand: `author` (a dictated description in, a rough graph out),
`gap-check` (the gaps of `forma query gaps` and three judgments, each as an
edit), `steer` (a requested change as edits), `architect` (a walk through the
graph with the author, one node at a time, that drafts what they agree and,
with no author to answer, records each stop as a question) and `capture` (a
saved run or code worth keeping drafted as a decision, a data model or a
signature, each with `from`, or as a pattern file). Each edits the files in
`graph/` in place, runs `forma fmt` and `forma lint`, moves a record's status
only with `forma record`, and reports `forma impact` against a copy of the
graph it started from. Its work is an ordinary diff: read it, then accept,
correct or reject it. A sixth, `shape-check`, edits nothing: it returns the rows
of `forma query shape` as the program gave them and four judged findings
(`layering`, `duplicate`, `misplaced` and `lopsided`), each with a request to
give `steer`. The skills are in
[plugins/forma/skills/](../../plugins/forma/skills/) and are checked by the
[evals](../../evals/README.md).
