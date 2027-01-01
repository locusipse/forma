# The architecture graph

A project can describe its architecture as a graph of nodes: its product, its
systems, the components inside them, the features that land on them, and the
decisions, proposals and open questions about them. Each node is a folder that
holds a JSON manifest. The `forma` program reads the graph, checks it and gives
each node its ID.

This guide covers what the program does today: `forma lint` (of a graph and of
a pattern folder), `forma fmt` on a graph, `forma id`, the derived SQLite view
with `forma view`, `forma query` and `forma note`, the server of the viewer
with `forma serve`, the structure check, `forma check` with
`graph/placement.json`, the eval data file and results file with `forma evals`
and `forma results`, the level four specs and the build plan with `forma
spec` and `forma plan`, what a builder reads with `forma units` and `forma
green`, the projections `forma render` and `forma diagram`, drawing a graph
from code with `forma extract` (with `forma extract-step`, its workflow's
steps, and `forma workflows`, which writes its folder), and the commands for
changing a graph: `forma impact`, `forma record`, `forma drop`, `forma ask`,
`forma intake` and `forma propose`. `forma record --since` only reads, listing what changed
status since a commit. The other commands are about projects, and the
[projects guide](projects.md) covers them: `forma .`, `forma project`,
`forma link` and `forma explorer`. `forma config` sets what can be set on a
machine ([settings guide](settings.md)), `forma queue` starts the
[queue loop](../../loops/README.md#the-queue-loop) and `forma skill show`
prints a plugin skill's file. These are all of the program's commands.
`forma queue`, `forma skill show` and the loop that `forma intake` starts are
not in Forma 0.3.0; they need a release after it.

## The files

A project keeps its graph in a `graph/` folder, one folder for each node:

```text
lending-desk/
└── graph/
    ├── PROD-01a27f54-e1b4-7c16-8ac0-73e3b151f328/
    │   ├── node.json      the product: the root of the graph
    │   └── background.md  a file the manifest lists
    ├── SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf/
    │   └── node.json      a system
    ├── LIB-01a27f54-e1bd-7800-a951-b0111119df74/
    │   └── node.json      a component of a system
    ├── ...
    └── placement.json     which files of the project belong to which node
                           (optional; see [Placement](#placement-and-the-structure-check))
```

Every folder of `graph/` is named by the ID of the node it holds and holds a
`node.json`; `placement.json` is the one file in `graph/` that is not a node.
The folders are flat: a node's place in the hierarchy is its `parent` field,
not the folder it sits in. It is one graph: a name or an ID is found whatever
the node's parent.

A working example is in [examples/graph/lending-desk/](../../examples/graph/lending-desk/).
A second, larger one with no code is [examples/graph/game-engine/](../../examples/graph/game-engine/):
a small game engine whose components are fine-grained where the inside matters.
`forma lint` and every command that finds a graph say in one line that the
program does not read `.kdl` files, when the graph folder, or the folder given
where a graph is expected, still holds them (the warning `kdl-files` where
node folders are there beside them).

## Node folders and the manifest schema

The JSON Schemas are in [schema/](../../schema/): `node.schema.json` for a
node or a record, and `pattern.schema.json` for a pattern's `pattern.json`.
Both are version 1, list every key and are embedded in the program, which
checks a manifest against them with the Go standard library only. A manifest
opens with `"forma": "node"` and `"version": 1`; keys are camelCase. A
decision, a proposal and a question each name at least one node in `about`.

An entry of `exposes` lists its terms in `names` (one or more). Terms that
share one promise or budget are one entry. It has at most one `promise` and
one `budget`; a budget is `{"measure", "under"}`: `measure` is required and
`under`, the limit, is optional and not empty when written. `takes`
and `fails` are lists; `gives` is one string, the operation's one result.

The program ignores every name that starts with a dot, in the graph folder,
in a node's folder and in a pattern's folder: such a file or folder is not
linted and does not make a node stale, so a file that a tool leaves behind,
such as `.DS_Store`, does not fail a folder. A listed file is still checked,
whatever its name. The product node, the one node of kind `product`, may not
have `"status": "parked"` (code `parked-product`); `parked` is the status of
other nodes.

A manifest lists its other files as `{"path", "type"}`, with a type of
`prose`, `example`, `exact-text`, `verdict`, `diagram` or `migration`, or in a
proposal `change` and `report`
([change sets](#forma-propose---base-folder---from-drop---undo-cost-dir-changed)). The
check reports each problem with the manifest's file and the path of the
field, such as `requires[0].node`, and fails a folder where:

| Code | Means |
|---|---|
| `syntax` | `node.json` is not JSON; the line and column are the error's |
| `duplicate-key` | An object repeats a key, so the file would not mean what it shows |
| `schema` | A field is missing, unknown, of the wrong type or not allowed for the kind: this holds an ID that is not a lowercase version 7 UUID with a known prefix, a prefix that is not the kind's, a feature with no `audience` and a kind outside the set |
| `unknown-file-type` | A listed file's type is outside the closed list |
| `unlisted-file` | The folder holds a file the manifest does not list |
| `missing-file` | A listed file is not in the folder |
| `file-outside` | A listed path leaves the folder, goes through a symbolic link, or names the manifest |
| `duplicate-file` | A path is listed twice |
| `folder` | The folder has no manifest, or is not named by the node's ID |
| `parked-product` | The product node has `"status": "parked"` |
| `edited-drop` | The text of a drop is not the text that was dropped |
| `bad-change` | The change set of a proposal cannot be read, or touches a drop, another proposal or a file outside the graph |

### Records, status and staleness

A decision, a proposal and a question are node folders like the others. A
record's manifest names the nodes it is about by ID in `about` (at least one),
and lists at most one file, of type `prose`, that holds its text. Its `parent`
is the scope it was written in. The schema holds the template of each kind:

| Kind | Status | Needs |
|---|---|---|
| `decision` | `accepted` or `superseded` | `about`; `supersededBy` when superseded, and not otherwise. May have `supersedes` |
| `proposal` | `open`, `accepted` or `rejected` | `about`. May have `undo`, a change set, and once rejected `notes` |
| `question` | `open` or `answered` | `about`, `options` (at least one), `undo` (`cheap`, `costly` or `one-way`). May have one `recommend`, a string, and once answered an `answer`, one of the `options` word for word |

A question is written by hand or by a skill like any node, by
[`forma extract`](#drawing-a-graph-from-code) with what the code does not
answer, or by [`forma ask`](#forma-ask---commit---json-dir-file---), which takes one as
JSON and writes its folder.

A fourth kind of record, the `drop`, is material and nothing to decide
([The inbox](#forma-drop---commit---name-name---product-name-dir-file---)).

A decision is replaced by another decision: `supersedes` and `supersededBy`
name one, never the decision itself. A record cites another in `cites`, each
as `{"ref", "superseded"}`; citing a decision that is superseded needs
`"superseded": true` on the cite, or the citation is an `uncited-supersede`
error. A record's status moves only with `forma record`, which writes that one
value in `node.json` and leaves every other byte
([below](#forma-record---by-ref---answer-option---notes-text---if-hash-hash---commit-dir-ref-status)).

Every node but a record may carry `"status": "parked"`. A parked node is left
out of the build plan and of the projections, and it stays in the graph: a
name or an ID ending finds it and every query answers for it. It is no unit,
so the plan has no wave for it, no unit waits on it and a parked feature lands
no change. Parking a node parks what is nested under it, at any depth: a node
is parked when its own status is `parked` or any node above it is. An active
node may not require a parked one (`parked-reference`): park it too, or unpark
what it requires. The product node may not be parked.

A node is stale when anything in its folder changes: the manifest or any file
the folder holds, except names that start with a dot, so a rewrite of a
manifest that only changes its spacing stales the node too. Its full name
counts too, because a unit's spec is named by it. A decision binds the nodes it
names and everything under them, so a decision that is added, changed,
superseded or removed makes stale the units it concerns; a proposal or a
question stales nothing. Parking or unparking a node makes stale the units that
require it. Then every unit that requires a stale unit is stale, through any
number of `requires`. The level four spec of a unit carries the prose file of
each accepted decision that binds it, quoted under Decisions; a superseded
decision is not given, and an open question or proposal is given under Not
decided.

### Names, parents and the product node

Folders are flat: a node's parent is the `parent` field of its manifest, an
ID. Every node except the product has a parent, records included. A record's
parent is the scope it was written in, any node that is not a record, and its
`about` list names the nodes it concerns, so a decision under the system
`engine` named `archetype-storage` is `engine.archetype-storage`. Moving a
node under another parent changes that one field and moves no folder.

`name` is a plain label with no dot, unique among the nodes that share a
parent. The program works out the full dotted name from the chain of parents,
such as `catalog.store.model`, and the product node adds no segment: a system
whose parent is the product is named by its own name. Renaming a node changes
its `name` field and moves no folder; the full names of the nodes below it
follow. Every reference inside a manifest (`parent`, `requires[].node`,
`about`, `supersedes`, `supersededBy`, `cites[].ref`) is an ID.

The graph has exactly one node of kind `product`, prefix `PROD`. It has no
parent, and its prose file is the product's background. A system or an outside
node takes it as its parent and no other node as parent (`folder`); every
other node has one, and a parent is never a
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
| `folder` (on `parent`) | A node other than the product has no parent, a system's or an outside node's parent is not the product, a parent is a record, the parents lead back to the node, or the parent's own folder has problems and is left out of the graph (each of its children is reported, so none is quietly left without a parent) |

## A node

```json
{
  "forma": "node",
  "version": 1,
  "id": "LIB-01a27f55-3574-7402-997d-e2304a7a1b68",
  "kind": "library",
  "name": "search",
  "parent": "SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf",
  "intent": "Turns search text into a list of books.",
  "pattern": { "name": "pure-library", "version": "1" },
  "requires": [
    { "node": "DM-01a27f54-e1bd-77ff-b96b-121e7753ee20", "uses": [{ "name": "Book" }] }
  ],
  "exposes": [
    {
      "names": ["find-book"],
      "takes": ["text"],
      "gives": "list-of Book",
      "promise": "Every word of a title finds the book.",
      "budget": { "measure": "Search 10,000 books", "under": "20ms" }
    }
  ],
  "files": []
}
```

A node has a name, a kind and an ID. A node whose `parent` is another node is
a part of it. The name has no dot. A reference on the command line writes a
nested node's name after its parent's, with a dot: `catalog.search.ranking`.
Inside a manifest a reference is an ID.

### Kinds

| Kind | ID prefix | What it is |
|---|---|---|
| `product` | `PROD` | The one root of the graph; its background |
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
| `drop` | `DROP` | What a person put in the inbox, word for word |

A kind outside this set is a `schema` error.

### Authored diagrams

The optional fields below live in `node.json`. Use the matching version of Forma to lint these manifests. Earlier versions reject unrecognized fields. To create a disposable example, run the following from the source checkout with a new destination directory.

```sh
python3 examples/diagrams/lending.py /tmp/lending-diagrams
forma lint /tmp/lending-diagrams
forma serve --page /path/to/forma-explorer/dist /tmp/lending-diagrams
```

The [example generator](../../examples/diagrams/lending.py) copies the Lending Desk graph and adds two borrowing scenarios, an activity, a state machine and an example deployment. The host and the paths are illustrative.

A feature can declare `sequences`, a nonempty list of scenarios. Each has a stable local `id`, a `title` and a nonempty ordered `messages` array. Scenario IDs are unique within a feature. Message IDs are unique within a scenario. Local IDs start with a lowercase letter and continue with lowercase letters, digits or hyphens.

Each message has an `id`, `kind`, `from` and `to`. Use full node IDs and distinct endpoints. The feature sends the first message. Once a node has received a message it can participate as a sender. A pending synchronous call gives its receiver control until it replies. All messages can include a display `label`.

| Kind | Required detail | Meaning |
|---|---|---|
| `call` | `operation` | Call a term named by the sender's requirement and exposed by the receiver. A reply must follow. |
| `signal` | `operation` | Send a one-way message under the same contract rules. |
| `reply` | `replyTo` | Name the innermost pending call and reverse its endpoints. Omit the operation. |

Use separate scenarios for alternative outcomes. By default scenarios are linear and may nest calls. Set `parallel: true` for a fork and join. Supply at least two adjacent call/reply pairs, each initiated by the feature. Pair order controls presentation only. All branches must return. A parallel call can contain a `fanOut` object with its own `messages` array. The receiver of that call initiates each inner call and must receive all its replies before replying to its own caller. Each group needs at least two adjacent call/reply pairs. All operations must be declared by the participants through requires and exposes. Message IDs are unique across the scenario. Nested groups and branch sequences can extend up to 32 levels below the root. Signals, replies and calls in linear scenarios cannot own groups.

For example, in an order check the feature calls catalog and pricing in parallel. On the pricing call, set `fanOut.messages` to the tax call and its reply followed by the discount call and its reply. Both calls originate at pricing. Keep the pricing reply alongside its call in the outer array. This records the join without requiring any execution history.

For a sequence that mixes ordered and parallel work, omit the scenario-wide `parallel` flag. Insert a message with `kind: "parallel"`, a unique `id` and `fanOut.messages` between complete call/reply pairs. The group has no endpoints of its own. Its branches start at the current owner and all must reply before the next step. Multiple groups may appear in one sequence.

A branch call may own `sequence.messages` instead of `fanOut`. That sequence runs at the receiver and can include its own parallel steps. For instance, pricing can load a quote, run tax and discount together, then publish the quote. In mixed lists and branch sequences each step is an adjacent owner call/reply pair, a parallel group, a choice or a loop. Linear scenarios without groups retain their nested calls and signals.

Use `kind: "alt"` for a choice. Its `choice.cases` array contains at least two alternatives. Give each case a unique local `id`, a distinct readable `guard` and a nonempty ordered `messages` list. Exactly one alternative runs. Guards describe the condition for readers. Forma never evaluates guard text.

Use `kind: "loop"` with a `loop` object containing a readable `guard`, integer `min` and `max` iteration counts and nonempty ordered `messages`. The minimum may be zero. The maximum must be positive and at least the minimum. Author the body once. Each iteration finishes before the next begins.

Both constructs take a unique message ID and an optional label. Place them between complete exchanges, including inside a parallel branch's sequence. The current owner initiates each path. Message IDs stay unique throughout the scenario, including across alternatives and loop bodies. Control blocks count toward the same 32-level depth limit.

A leaf call may declare `"compensate": "release"` to undo a successful operation after a later failure. The sender must require this separate operation from the same receiver. Register one undo per completed exchange, including a successful fallback. Unwind completed steps and iterations in reverse order, following only selected paths. After a parallel group settles, unwind successful work in reverse authored branch order, independent of scheduling. Keep the original failure visible even when every undo succeeds.

A compensable call can also carry `"compensationPolicy": {"maxAttempts": 2, "manualRetry": true}`. The positive limit includes the first undo attempt. Without a policy the undo runs once. After exhaustion, manual retry pauses cleanup for a decision. Approval allows one fresh attempt at the same undo. Rejection or a failed manual attempt leaves it outstanding. Continue with the remaining operations without repeating successful work. Keep undo operations idempotent so a timeout after a side effect is safe to retry.

A leaf call can declare `"retry": {"maxAttempts": 2, "recovery": "approve-backup"}`. The limit includes the initial attempt and must be at least two. The optional recovery names a different operation required by the sender and exposed by the same receiver. After exhausting the primary attempts, one successful recovery can supply the original reply. Each iteration and parallel branch has its own attempt count. Put the policy on the individual call inside a group or control block. The diagram describes expected behavior. The workflow implements the retry and fallback.

For example, to review a list of orders, use a loop with a choice in its body. One case can approve a preapproved order directly. The other can start a parallel group to check catalog and pricing. Put the record call and its reply after the choice inside the loop, then put the finalization call and its reply after the loop. Both checks must return before recording a verified order. The next iteration reuses the same authored message IDs.



A feature can also declare an `activity`. An architecture node can declare a `stateMachine`. Each names an `initial` step and lists `steps` with unique local IDs and titles. Each optional `next` entry has a destination step ID in `to`, an `event` and an optional `guard`. Guard text is descriptive. Forma never evaluates it.

Each step may have a `kind`. Use `state` in a state machine or `action` in an activity. Either accepts `final` with no outgoing transition. Omitting the kind preserves existing steps. The initial step is a reference and may itself be an action or decision.

An activity can model a choice with a `decision` and a `merge`, or concurrent work with a `fork` and a `join`. A decision needs at least two outgoing flows with distinct nonempty guards. A fork needs at least two distinct targets. Both merge and join require multiple incoming flows and a single outgoing flow. Use merge for alternatives and join to synchronize branches. See the generated Lending Desk activity for a guarded choice.

Systems, services and command-line nodes can declare `deployments`, a list of objects with `environment`, `host` and `artifact` strings. Data models already declare their entities and fields. No duplicate class definition is needed.

### Fields of a manifest

| Field | Holds |
|---|---|
| `intent` | What the node is for |
| `pattern` | `{"name", "version"}`: the pattern it follows |
| `requires` | A list of `{"node", "uses"}`: a node it may use by ID, and what it uses of it (`uses` is a list of `{"name"}`). An entry may instead be a [link to another project](#links-to-another-project) |
| `exposes` | A list of what it shows to others: `names`, `takes`, `gives`, `fails`, `promise`, `budget`, and an optional `id` |
| `owns` | What it alone is responsible for |
| `invariants` | What must always hold |
| `accept` | On a feature or an architecture node: lines that prove it, each with a `name` and its `given`, `when` and `then` lists, one entry or more each |
| `from` | Where the node came from |
| `entities` | On a data model: each entity has a `name`, its `fields` (a `name`, a `type` and an optional `unique`) and what it `belongsTo` |
| `files` | The other files of the folder, each `{"path", "type"}` |

### Types and reach

Each entry of `takes`, `gives` and `fails`, and the `type` of an entity's
field, names a type. A type is one of:

- a neutral type: `text`, `whole`, `number`, `truth` or `bytes`, in lower case;
- `list-of <type>` or `optional <type>`, which can be written one after the
  other (`optional list-of text`);
- a name that some node of the graph exposes. An entity of a data
  model is a name only when its data model exposes it: `"names": ["Book",
  "Copy"]`.

Anything else is an `unknown-type` error at that entry. Ranges and sizes are
invariants, not types.

A node whose parent is another node, other than a system or the product, is
seen through its parent's edge. A `requires` that names such a node is a
`nested-reach` error unless the requiring node is the parent or is under the
parent at any depth (a sibling or a descendant of a sibling, for instance). A
feature's `requires` is checked the same way. To use what a part offers, a node
outside requires the parent, and the parent exposes it. A direct child of a
system is not under the system by this rule.

A feature owns and exposes nothing. An outside node has only `intent`,
`exposes`, `from` and `invariants`. A record has the fields under
[Records](#records).

Other fields of a manifest:

- `audience`, `"product"` or `"internal"`: required on a feature, with no
  default.
- `class`, `"burn"`, `"budget"` or `"migrate"`: how replaceable the code of an
  architecture node is.
- `state`, `"kept"`: the node's code stands as it is.
- `flagged`, `true`: a node where the inside matters.

A field a kind does not take is a `schema` error with the path of the field.

### Records

A decision, a proposal and a question are nodes. Their prose is the one file
the manifest lists, of type `prose`. [Records, status and
staleness](#records-status-and-staleness) above holds their templates, the
statuses, `cites` and `forma record`.

## Links to another project

A `requires` entry may reach an item that another
[project](projects.md) exposes:

```json
{"project": "PRJ-01a2a585-0d90-7689-9a19-bf85a08178b6",
 "item": "EXP-01a2a585-0d90-7689-9a19-bf85a08178b8",
 "follow": "latest",
 "checked": {"version": "0.2.0", "commit": "<full hash>"}}
```

| Key | Meaning |
|---|---|
| `project` | The other project's ID |
| `item` | The `id` of an entry of `exposes` there |
| `follow` | `latest`: the record moves when the item changes. `pinned`: it stays until it is moved |
| `checked` | What the link was last checked against: the commit of the other project's folder, and its `version` then, left out while it had none |

A link names nothing else of the other project, and has no `node` and no
`uses`. It is not an edge of the graph: the view, the queries, the diagrams
and the build plan leave it out, and a unit's spec lists it by its two IDs
without its contract. A change of its record changes `node.json`, so a unit
that holds the link goes stale, and so does every unit that requires it. A
system is not a unit: a link on one makes nothing stale.

[`forma link`](projects.md#links-between-projects) writes a link, reports its
state and moves its record.

`forma lint` checks the form of a link and reads no other project. It refuses
a link to the graph's own project and a second link of one node to the same
item.

An item gets its `id` from `forma id --expose <name> [dir] <node>`, where
`<name>` is a name of the entry and `<node>` a full name or an ID ending. It
writes the ID into the manifest once and prints it. No other command adds one
to a graph. `forma lint` refuses an ID that is not `EXP-` and a UUID, or that
two entries share. `forma propose --edits` keeps the IDs that are there and
refuses one it does not know.

## IDs

Every node has an ID: its prefix, a hyphen and a version 7 UUID (RFC 9562) in
lowercase, such as `ADR-01a27f55-3574-7406-b795-240fc5787d24`. Only the
program mints one. IDs minted in turn sort by the time they were minted. The
short form is the prefix and the last eight characters, `ADR-c5787d24`.

An ID does not change when a node moves or is renamed. The prefixes are
`PROD`, `FEAT`, `SYS`, `SVC`, `LIB`, `DM`, `CLI`, `OUT`, `ADR`, `PROP` and `Q`.
The folder is named by the ID. The graph lists its nodes in the order they were
minted, so a list of nodes, children, evals or gaps follows it.

## `forma lint [dir | pattern-folder]`

`dir` is the project folder, or the `graph/` folder itself; it defaults to the
current folder. It lints the node folders: the
[checks of a folder](#node-folders-and-the-manifest-schema) and the checks
across nodes. A path to a pattern's folder, or to its `pattern.json`, is
checked as a [pattern](#patterns) instead. Lint prints every problem as
`file:line:column: severity: message [code]`, then a count; the position is
that of the manifest, and the message names the path of the field. It exits 1
if there is any error, 0 if there are none, and 2 if it cannot find or read
the graph.

Besides the codes of [the folders](#node-folders-and-the-manifest-schema) and
[the names and parents](#names-parents-and-the-product-node), these are
errors:

| Code | Means |
|---|---|
| `wrong-kind` | `supersedes` or `supersededBy` names a node that is not a decision; `requires` names a node that is not an architecture or outside node |
| `unknown-type` | A `takes`, `gives` or `fails` entry, or a field's `type`, is not a neutral type, a name some node exposes, or `list-of` or `optional` followed by one of those |
| `nested-reach` | A `requires` names a node whose parent is a component, from a node that is not under that parent |
| `parked-reference` | An active node requires a parked node |
| `unknown-language`, `bad-path`, `duplicate-placement`, `duplicate-path` | In `placement.json`: a language outside the five; a path that is empty, absolute or leaves the project folder; a node placed twice; two nodes with the same path (see [Placement](#placement-and-the-structure-check)) |
| `unknown-repository` | In the `placement.json` of a [project folder](#placement-in-a-project-folder): a place names a repository the project does not have |

Warnings never fail the graph:

| Code | Means |
|---|---|
| `no-evals` | A node other than a record, an outside node or the product has no `accept`, `invariants`, `budget` or `promise` |
| `no-contract` | A `requires` has no `uses` |
| `unexposed` | A `uses` names something the required node does not expose |
| `no-pattern` | An architecture node other than a system or an outside node has no `pattern` |
| `no-placement` | The graph has a `placement.json`, and an architecture node other than a system or an outside node has no entry in it |
| `kdl-files` | The graph folder holds `.kdl` files, which the program does not read |

A parked node is not checked for these warnings.

### Patterns

A pattern says what a good node of one kind looks like. It is a folder of its
own, named by the pattern and kept outside `graph/`, that holds `pattern.json`
and the files it lists. `forma lint <folder>` checks it, prints its problems
as it does for a graph, and exits as it does. It never builds the examples:
that belongs to whoever keeps the library of patterns. Pinning a project to a
revision of such a library is not built.

```json
{
  "forma": "pattern",
  "version": 1,
  "name": "bounded-lookup",
  "patternVersion": "1",
  "kind": "library",
  "skeleton": "exposes one lookup operation that takes the query and a limit\ngives a list of the records found, never more than the limit",
  "rules": [
    "The operation takes a limit and never returns more records than it.",
    "An empty query fails with a named error and returns no records."
  ],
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

| Field | Needed | Holds |
|---|---|---|
| `name`, `patternVersion` | Yes | The pattern's name, which names its folder, and its version |
| `kind` | Yes | The kind of node it applies to: any kind but a record |
| `skeleton` | Yes | The outline of a node that follows it |
| `rules` | Yes, one or more | What a node that follows it must meet |
| `purpose` | Yes | The path of the prose file that says what a node of this kind is for; listed as `prose` |
| `good`, `bad` | Yes | The path of a good example and of a bad one, each listed as `example` |
| `class` | No | The starting disposability class of such a node: `burn`, `budget` or `migrate` |
| `flagged` | No | `true` when such a node starts flagged |
| `from` | No | Where the pattern came from, as on a node |

[examples/patterns/](../../examples/patterns/) holds a complete one. The file
rules of a node folder apply to it, and so do these errors: the pattern's
folder is not named by the pattern (`folder`), and `purpose`, `good` or `bad`
names a path that is not listed, or is listed with another type (`folder`, on
that field). A field that is missing or of the wrong type is a `schema` error.

## References

On the command line, `forma id` and the arguments of the queries take a
reference: a node's name (dotted for a nested node, such as
`catalog.search.ranking`) or any unique ending of an ID, with or without the
prefix and in any case. A name wins over an ending. An ending that fits two
IDs is an error. Inside a manifest and in `placement.json` a reference is a
full ID, never a name, so renaming or moving a node leaves every reference
whole.

`supersedes` and `supersededBy` name a decision. `requires` names an
architecture node or an outside node, not a record or a feature. `about` may
name any node. Another kind is a `wrong-kind` error.

## `forma fmt`

`forma fmt` gives every manifest that has no `id` one, minted for its kind and
written as one more key after `version`, and names the folder by it:
`graph/draft/` becomes `graph/<ID>/`. It changes nothing else, not another
byte of the manifest, and leaves a node that has an ID alone, whatever its
folder is called (`forma lint` reports that). A manifest with no known kind is
reported and gets no ID. It prints the manifest's old path, the ID and the new
folder; `--check` writes and renames nothing and exits 1 if a folder would
change. Names that start with a dot are not looked at.

When a graph has problems, `forma fmt` reports them, goes on to the other
graphs and exits 1 at the end. Run `forma fmt` before `forma lint` on a graph
that was just written.

## `forma id [--expose <name>] [dir] <ending>`

Prints the node whose full ID ends with the text, in any case and with or
without the prefix, on one line: its ID, kind, dotted name and the path of
its manifest (`node.json`, with no line number), separated by tabs. When no node or several nodes
fit, it prints the candidates on the error stream and exits 1.

With `--expose` it mints the ID of an
[exposed item](#links-to-another-project) instead.

## Placement and the structure check

The graph says which node may use which: the `requires` entries are its edges.
The structure check reads the project's code and fails an import the edges do
not allow. It needs to know which files belong to which node, and that is
written in `graph/placement.json`, apart from the nodes, so that no node carries
a path.

### `placement.json`

One entry of `places` for each node that has code:

```json
{
  "forma": "placement",
  "version": 1,
  "places": [
    { "node": "LIB-01a27f54-e1bd-7800-a951-b0111119df74", "path": "src/catalog/search/", "language": "go" },
    { "node": "CLI-01a27f55-a805-76ac-86ce-922571c8e46b", "path": "src/lending/desk/", "language": "go" }
  ]
}
```

- `node` is the node's full ID.
- `path` is relative to the project folder (the folder that holds `graph/`),
  written with `/`. A path that ends in `/` or has no extension is a folder and
  holds every file below it; any other path is one file.
- `language` is `go`, `c`, `cpp`, `ts` or `js`. It chooses the reader that
  finds the imports: one for C and C++ (quoted includes and named modules), one
  for TypeScript and JavaScript (relative imports) and one for Go (import paths
  under the module of `go.mod`). A file is read by the reader its extension
  names. Go imports are resolved with the nearest `go.mod` in the folder the
  check reads (`--code`, below) or in the folders above it up to the project
  folder; without one, no Go import is resolved and the check prints a
  warning. A Go import names a package, which is a folder, so a Go node is
  placed on a package folder: a Go entry whose path is a file
  (`src/lending/desk/main.go`) is an error, `bad-path`. Other languages may
  place a node on one file.
- A file belongs to the node whose placed path is the longest prefix that holds
  it, so a nested node's folder inside its parent's folder belongs to the
  nested node, and a TypeScript, JavaScript, C or C++ file can be placed apart
  from its folder. A file that no path holds belongs to no node.

`forma lint` checks the file together with the graph and prints its problems
in the same form, with the field in the message, such as `places[2].path`.
These are errors: a file that is not JSON (`syntax`); a field that is missing,
unknown or of the wrong type (`schema`); an ID that names no node
(`unknown-reference`); a node that is not an architecture node, or is an
`outside` node, whose code is not the project's (`wrong-kind`); a language
outside the five (`unknown-language`); a bad path (`bad-path`; for Go, also a
path that is a file); a node placed twice (`duplicate-placement`); and two
nodes with the same path (`duplicate-path`). A node or a path is a duplicate
of an earlier entry even when that entry has another error. The lint does not
check that a placed path exists. A system may be placed like any node, and the
longest path still decides. When the file exists, an architecture node other
than a system or an outside node that has no entry gets the warning
`no-placement`, which never fails.

### Placement in a project folder

A [project folder](projects.md) holds no code, so there each place also names
the repository it is in, by its name in `project.json`:

```json
{ "node": "LIB-01a27f54-e1bd-7800-a951-b0111119df74", "repository": "engine", "path": "src/catalog/search/", "language": "go" }
```

- `repository` is required on every place. A name the project does not have is
  an error, `unknown-repository`.
- `path` is relative to that repository's folder, and `.` is all of it. Two
  repositories may each have a place with the same path. A node is still placed
  once.

A graph beside its code takes no `repository`: the key is an error there,
`unknown-property`. A folder is a project folder when its `project.json` is a
Forma [manifest](projects.md#projectjson), or it has a `project.json` and is a
folder of Forma's home.

### `forma check [dir] [--code <folder>] [--json]`

`forma check` runs the structure check on the folder `dir` (default: the
current folder), which must hold a `graph/` folder of node folders; with any
other folder it exits 2. The check loads the graph and
`placement.json`, reads the imports of the files under `--code` (default:
`dir`) and reports one finding for each import that crosses from one node into
another the graph does not allow. The placed paths are always relative to the
project folder, `dir`: `--code` only chooses which part of the project is read,
and must lie inside it. With `--code dir/src`, the file `dir/src/a/b.go` is
the path `src/a/b.go`, and Go imports are resolved with `dir/src/go.mod`, or
with the nearest `go.mod` above it, up to `dir`. An import that leaves the
folder `--code` names but stays in the project is checked too. `dir` may also
be the graph folder itself (a folder called `graph` that holds node folders):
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
`graph/placement.json` or a file it cannot read. If the graph or
`placement.json` has an error, the check prints it, checks nothing and exits 1:
run `forma lint`. With `--json` it writes one document on the output,
`{"problems": [...], "findings": [...]}`, each entry with `file`, `line`,
`column`, `code` and `message`; `problems` holds the errors of the graph and
`placement.json` that stopped the check (and `findings` is then empty), and it
is empty when the check ran.

In a [project folder](#placement-in-a-project-folder) `forma check` reads the
repositories where this machine has them
([`repositories.json`](projects.md#repositoriesjson)): the working tree at the
recorded path, not a linked worktree. `--code` is not taken (exit 2). Each
repository that has places is checked by itself:

- A finding names its repository, and its file is relative to it:
  `engine: src/a/a.go:3:8: error: ...`.
- A repository that is not on this machine is reported as
  `web: not checked: ...`, the last line lists it after `not checked:`, and the
  check exits 1.
- An import from one repository into another is not resolved, so it is neither
  allowed nor a finding. This includes a relative path that leaves a repository
  and a Go import of another repository's module.
- Go imports are resolved with the `go.mod` at the repository's root. A module
  in a folder below the root is not resolved, and the check warns when the root
  has no `go.mod`.

With `--json` each finding also has `repository`, and the document has a third
list, `repositories`, of those with places: `{"name", "checked", "places",
"files"}`, and `reason` on one that was not checked. The list is left out when
errors stopped the check.

Code in node A may import code in node B when:

1. A and B are the same node; or
2. B is under A (at any depth of `parent`), or is one of the nodes of A when A
   is a system; or
3. a chain of one or more `requires` edges leads from A, or from a node A is
   part of, to B or to a node B is part of. The chain may pass through any
   nodes, so `a requires b` and `b requires c` allow `a` to import `c`; the
   edges run one way, so `b` may not import `a`. A node is part of the node it
   is under, up to its system, so a nested node has the `requires` entries of
   the node around it, and a node in a system has the system's. The product is
   no part of anything.

Anything else is a finding. A node does not import the node it is under,
and two nodes of one system do not import each other, unless a `requires`
says so. Only the edges are read: `uses` entries and what a node `exposes` are
not checked against the import. An import is not checked when the importing
file or the file it reaches belongs to no node, when it leaves the tree
(another module, the standard library, a package), and, for Go, when the file
is a `_test.go` file. An outside node is not code, so a `requires` of one never
makes an import legal.

The [example](../../examples/graph/lending-desk/) has a `placement.json` and a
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
itself (a folder named `graph` that holds node folders), they are in its
parent's `.forma/`, so naming the project folder and naming `graph/` use the
same databases.

### `forma view [dir]`

Reads the graph and writes `.forma/view.sqlite` from it, replacing the old
one, then prints how many nodes, edges, evals and gaps it holds. It refuses a
graph with lint errors: it prints the problems as `forma lint` does, on the
error stream, writes nothing and exits 1. Warnings do not stop it; they become
the `gaps` query. It exits 2 if it cannot find or read the graph or write the
file.

The view holds what the node folders say and, once `forma results` has loaded
one, the results of a runner (kept in `.forma/results.json`, which a rebuild
reads). Building it again from the same files gives the same answers to the
same queries, byte for byte, wherever the folder is. The view records a hash of
the files it was built from (their names relative to the graph folder and
their bytes) and the version of its own tables.

| Table | One row for |
|---|---|
| `nodes` | A node: full and short ID, kind, dotted name, parent, system, file, line, intent, audience, class, state, flagged, pattern and its version, status and undo of a record, and the time in its ID |
| `records` | A decision, proposal or question: its options, its recommendation, its answer, the accepted decisions that bind its answer, and a hash of its folder, of the nodes it is about (their names, kinds and intents) and of those decisions |
| `edges` | A `requires` (with its `uses`), `about`, `supersedes`, `superseded-by` or `cites` line, per target |
| `exposes` | A name a node exposes, with its promises, budgets, `takes`, `gives` and `fails` |
| `evals` | An `accept`, `invariant`, `promise`, `budget` or `contract` |
| `results` | The status a runner reported for an eval |
| `gaps` | A warning of `forma lint` |
| `shape` | A finding about the shape of the whole graph: an orphan, an unlanded feature, a cross-system requirement or a hub |
| `meta` | The graph hash, the hash of the graph without its drops, proposals and questions, the schema version, and the graph hash and runner of the loaded results |

A node's *parent* is the node its `parent` field names; the product has none.
Its *system* is the system it is under; a node under the product only, such as
the product itself or an outside node, has none. A file is written relative to
the graph folder, with slashes: it is the node's `node.json`.

An eval has its own ID: the node's full ID, the kind and a count of that kind
in the node, in manifest order, such as `FEAT-01a27f54-...:accept:1`. The ID holds
while the node's entries do not move. A `promise` or `budget` is one eval of its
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
| `node <ending>` | One node with its fields, its parent, its children (the nodes whose parent it is), how many nodes it requires and how many require it, and its evals counted by status. A record's text is its prose file; so is the product's, which is its background |
| `neighbours <ending>` | `requires`: what it requires, and `required_by`: what requires it, each with the names it uses; by name |
| `closure <ending>` | Everything it requires, directly or not, nearest first, with the number of `requires` edges that reach it; a cycle is followed once |
| `thread <feature>` | The same for a feature: every component it lands on, with `depth` 1 for those it names itself |
| `dependents <component>` | Every feature that lands on an architecture or outside node, directly (depth 1) or through the nodes between |
| `evals <ending>` | The checks of one node in manifest order, its contracts last: ID, kind, text, subject, `under` of a budget, the given, when and then of an accept (or the provider and what it exposes, of a contract), file, line, `status`, `stale` and the runner's `result` (its `detail` and a budget's `measured`) when it gave any |
| `status [ending]` | The roll-up of a node's evals: `fail` when any failed, `pass` when it has evals and every one passed, `unknown` otherwise, with the `total` and the `counts` of `pass`, `fail`, `skip`, `stale` and `unknown`, and `stale_fail`: how many of the stale results had status `fail` (they are counted in `stale` too, so `stale_fail` is not added to the `total`; a stale result is neither `pass` nor `fail`, so a node with only stale results is not `fail`). With no ending, every node, in graph order, as `nodes` |
| `queue [system]` | Open questions and open proposals, oldest first by the time in their IDs. With a system, those in its files or about a node of it |
| `record [ending]` | One decision, proposal or question as a person decides on it: its text, its `options` (a proposal's are to accept or reject it), its `recommend`, `answer` and `undo`, the nodes it is about with their intents, and a `hash` of its folder, of those nodes' names, kinds and intents and of the decisions that bind it, which tells whether any of it changed since it was read. An open question or proposal also has `decisions`, the IDs of the accepted decisions about a node it is about or about a node above one; the answer holds each of them once, with its text, as `decisions`. With no ending, every open question and every open proposal that holds no change set, oldest first, as `records`. A proposal with a change set has it as `change`, and a rejected one its `notes` |
| `inbox` | Every drop with its `status`, how many `lines` it has and when it was dropped (`minted_at`), oldest first, and the lines a change set made from edits did not use (`unplaced`). `node <drop>` gives its text |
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
generated again. Both commands read the node folders, not the view, so they
need no `.forma/` folder, and both refuse a graph with lint errors as `forma
view` does: they print the problems on the error stream, write nothing and
exit 1. They exit 2 if they cannot find or read the graph, name no such view
or node, or cannot write the file.

### `forma render [dir] <view>`

Writes one quick view as a document in `generated/` in the project folder,
beside `graph/` (the project folder is found as for `forma view`). Unlike
`.forma/`, `generated/` is meant to be committed: it is what a reader opens.
The only view so far is `product`, which writes `generated/product.md`.

The product view reads as a PRD. It opens with the product's name and, as the
background, the prose file of the product node, a paragraph to a line (a text
of the graph never opens a heading, list or fence of its own); with no prose
file it opens with the name alone. It holds every feature whose audience is
`product` and no feature whose audience is `internal`, and it names no
component. For each system that has product features it writes the system's
name and intent, then each of its features in graph order (the order the nodes were minted): its name,
its intent, a short ID for reference, and its `accept` lines with their
`given`, `when` and `then`. A feature belongs to the system it is under; those that
are under none come last, under "Across the product".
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
level, the systems and the outside nodes under the product, which is not
drawn. The first argument is a folder only
if it holds a `graph/` of node folders or is a graph folder; otherwise it is a node, even
where a file or folder of that name exists. A folder that holds no graph is
a usage error.

The node is drawn as a box that holds the nodes under it (for a system, its
components), with the `requires` edges among them. Around the box
are the nodes it requires and the nodes that require it, each as a dashed
rounded box, whatever their depth. An edge is labelled with the names it uses
that the required node exposes, and with nothing else, so a name that is not
exposed is not shown. A node with nothing under it is one box with its
neighbours. Features, records and parked nodes are not drawn in a diagram, and a parked node cannot be opened: they are in the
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

`GET /api/graph?diagrams=1` includes an optional `diagrams` object keyed by node ID. Each entry holds the node's authored diagrams and any entity declarations. The response hash covers these declarations. Plain `GET /api/graph` omits the object, so a viewer can poll for hash changes cheaply.

### `forma explorer [--no-open] [--port N] [--page DIR] [dir]`

Serves the graph of `dir`, by default the current folder, and opens it in the
default browser (`open` on macOS, `xdg-open` on Linux). It runs in the
foreground on `127.0.0.1`, prints the address, and stops after five minutes
without a request or on Ctrl-C. Run it again to reopen. The
[terminal screen](projects.md#the-terminal-screen) of a project serves it the
same way.

| Flag | Meaning |
|---|---|
| `--no-open` | Print the address and do not open the browser |
| `--port N` | The port. Without it, 7457, or a free port when 7457 is taken. With it, a taken port is an error |
| `--page <folder>` | A folder of a built page to serve in place of the packaged viewer |

A build with no packaged viewer (`make build`) needs `--page`, and exits 2
without it; `make build-explorer` packages the viewer. When the browser cannot
be opened, the command says so and keeps serving.

### `forma serve [dir] [--port N] [--page <folder>] [--idle-exit duration]`

Serves one project's graph to a page in a browser on the same machine. The
program does the work: the page asks it, over HTTP, the questions `forma query`
answers and the notes `forma note` keeps, and draws what comes back.

```
forma serve examples/graph/lending-desk --page ../forma-explorer/dist
forma: serving at http://127.0.0.1:7457/ (Ctrl-C stops it)
```

Clone [Forma Explorer](https://github.com/locusipse/forma-explorer) beside Forma.
Run `make build-explorer` to package Explorer in `bin/forma`. Set
`EXPLORER_DIR=/path/to/forma-explorer` for another checkout. Run
`bin/forma serve /path/to/project` to open the product overview at the
printed address. The packaged binary needs no Node installation at runtime.
The ordinary `make build` remains independent of Node and the viewer checkout.

Forma Explorer pauses automatic reads when the tab is hidden or after five
seconds without input. Returning to the tab or interacting with it resumes
updates. By default, `forma serve` exits after five minutes without a request,
starting at launch or when the last response finishes. Run the same command
again to reopen a saved link. Use `--idle-exit 0` for continuous serving.

The overview links to architecture diagrams, feature threads, evaluation
alerts and the author queue. Select a node to see its contracts, notes and
checks. Use `--page` for a separate build with an optional filtered Centurion
observation index. Only serve a dedicated page directory. The embedded build
includes no project data. See the [viewer guide](https://github.com/locusipse/forma-explorer).

| Flag | Meaning |
|---|---|
| `--idle-exit duration` | Stop after this much inactivity. Defaults to `5m`. Use `0` to keep serving until stopped. |
| `--port N` | The port. Default 7457. `0` lets the system pick one; the address printed is the one to open |
| `--page <folder>` | A folder of a built page to serve at `/`. Overrides the packaged viewer. A CLI built without a viewer shows setup instructions when omitted. The folder must exist |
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
| `GET /api/projects/<ID>/graph` | The graph of [another project](#other-projects), in a project folder only |
| `GET /api/projects/<ID>/query/<name>?ref=<ending>` | The same query on that graph |
| `GET /api/projects/<ID>/notes` | Its notes, with `?node=<ref>` those of one node |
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
| `product` | The product node, which is not among the `nodes`: `id`, `short` and `name`. The page asks the `node` query, by this ID, for its intent and background. Left out of an answer for a graph with no product node |
| `nodes` | Every node but the product, in graph order: `id`, `short`, `name` (the dotted name), `kind`, `parent` (an ID, or `""` for a node directly under the product, which the answer leaves out), `system` (a name, or `""`), `level`, `depth`, `audience` (of a feature), `class`, `state`, `status` (of a record), `flagged`, `evals` and, on a node with nodes under it, `inside` |
| `nodes[].level` | The level the node sits on: the atlas is level 1, a system level 2, the components in a system level 3. So 1 for an outside node and a record under the product, 2 for a system, 3 for a component of a system however deeply it is nested. A record under a system or a component sits on the level of its parent. Level 4, the spec of a component, is written by the program and is not a node. A feature is not on a level, so its `level` is `null` |
| `nodes[].depth` | The number of nodes from the top of the graph to it, itself included: 1 for a system, an outside node and a record under the product, 2 for a component directly in a system, 3 for one under that, and so on. `null` for a feature |
| `nodes[].evals` | The roll-up of `forma query status`: `status` (`pass`, `fail` or `unknown`), `total` and `counts` of `pass`, `fail`, `skip`, `stale`, `stale_fail` (the stale results that said `fail`, also counted in `stale`) and `unknown` |
| `nodes[].inside` | What is inside the node, on a node that has nodes under it only and left out on every other: a system's components are inside the system, nested components inside their parent, at any depth. Features and records are not inside anything. `status` is the roll-up rule applied to the evals of all the descendants together: `fail` if any fails, else `stale` if any result is stale, else `pass` if there are evals and all pass, else `unknown`. `counts` (`pass`, `fail`, `skip`, `stale`, `stale_fail`, `unknown`) sums the evals of the descendants, not the node's own. `failing` and `stale` are the dotted names of the descendants whose own roll-up is fail or stale, in graph order (a descendant that is both is listed under `failing` only), `[]` when none. `stale_failing` is the dotted names of the descendants whose `stale_fail` is above 0, in graph order, whatever their own roll-up (so a name can be in `stale_failing` and in `failing` or `stale`), `[]` when none. The node's own `evals` and its colour do not change. Added to version 1 while it is a draft |
| `nodes[].links` | In a [project folder](#other-projects) only, on a node that has links; left out otherwise |
| `project` | `{"id", "name"}` of the project, only in the answer of `/api/projects/<ID>/graph` |
| `edges` | Every reference, in graph order, with none to the product: `from` and `to` (IDs), `kind` (`requires`, `about`, `supersedes`, `superseded-by` or `cites`), `uses` (a `requires` edge's names, each `{name, access}`) and `superseded` (of a `cites` edge that says so) |

A node's `audience`, `class`, `state`, `status` and `inside`, and an edge's
`uses` and `superseded`, are left out when empty; every other field is always there.
`internal/cli/testdata/serve/lending-desk.graph-view.json`
is this answer for the lending desk example with a runner's results loaded;
`go test ./internal/cli -run TestServeGraphFixture -update` rewrites it, and the
test fails when it is not what the server answers. The answers of the queries
the page asks are kept the same way in `internal/cli/testdata/serve/lending-desk.queries.json`
(`TestServeQueryFixture`). The answers for a project with a link in each of the
states `current`, `changed` (pinned and behind), `broken` and `unresolved` are
`linked.graph-view.json`, `linked-project.graph-view.json` (the graph of the
linked project) and `linked.queries.json` in the same folder
(`TestServeLinkedFixtures`). The game engine example, with no results, is kept in
`internal/cli/testdata/serve/game-engine.graph-view.json` and
`internal/cli/testdata/serve/game-engine.queries.json` (the product and the thread of each
feature) by `TestServeGameEngineFixtures`. After reviewing changes, copy these files
into Forma Explorer's `testdata/` and run `make viewer-test` in Forma to compare them.

#### Other projects

When the served graph is a [project folder](projects.md), a node with
[links](#links-to-another-project) lists them in `links`, in the order of its
`requires`:

```json
{
  "other_project": "PRJ-01a2b000-0000-7000-8000-000000000002",
  "item": "EXP-01a2b000-0000-7000-8000-0000000000a1",
  "follow": "pinned",
  "state": "changed",
  "versions_behind": 1,
  "other_project_name": "shop",
  "item_names": ["run"],
  "item_node": "SYS-01a2b001-0000-7000-8000-000000000002"
}
```

| Key | Value |
|---|---|
| `other_project`, `item` | The IDs the record holds |
| `follow` | `latest` or `pinned` |
| `state` | `current`, `changed`, `broken` or `unresolved`, as [`forma link list`](projects.md#forma-link-check-and-forma-link-list) reports it. Serving moves no record |
| `versions_behind` | The other project's versions after the checked commit, or `null` when they cannot be counted |
| `other_project_name` | Left out when this machine does not have the project |
| `item_names`, `item_node` | The item's names and the ID of the node that exposes it, at the other project's last commit. Both left out when the item cannot be found |
| `problem` | Only on a broken or unresolved link: why |

The other projects are read on every request, so `links` can change while
`hash` stays the same.

`/api/projects/<ID>/...` answers for a project of Forma's home, found by its ID
only, never by a name or a path. `<ID>/graph` and `<ID>/query/<name>` answer as
`/api/graph` and `/api/query/<name>` do, from that project's folder as it is
now, committed or not (a link reads only committed state, so the two can
differ). The answers are read-only: any method but `GET` is 405. A project this
machine does not have, one whose manifest cannot be read and one with no graph
are 404; a graph with lint errors is 409 with its problems, the files relative
to that graph. Nothing git would show is written in the other folder: its view
is kept in the served project's `.forma/linked/<ID>/`.

A graph beside its code has no `links` and no `/api/projects/` route.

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
replacing the old file, and prints how many evals it holds. The evals of a
parked node, and of every node under it, are not in the file: the view still
answers `forma query evals` for them, but a runner is not asked to run them. It refuses a graph
with lint errors as `forma view` does: it prints the problems, writes nothing
and exits 1. It exits 2 if it cannot find the graph or write the file. The
file is generated: a runner reads it and nobody edits it.

```json
{
  "forma": "evals",
  "version": 1,
  "graph": "<hash of the graph files, drops, proposals and questions left out>",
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

The evals come in the order of the view: the nodes in graph order, then each
node's evals as its manifest states them, its contracts last. Fields by kind:

| Kind | Fields besides `id`, `node`, `name`, `kind` and `text` |
|---|---|
| `accept` | `given`, `when` and `then` (each present when the accept has such lines). On a feature also `lands`: the full IDs of the nodes it requires |
| `invariant` | none |
| `promise` | `subject`: the names the `exposes` line exposes |
| `budget` | `subject`, and `under`: the limit, as written, empty when the budget has none. `text` says what is measured |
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
  now, drops, proposals and questions left out) loads, a warning says so, and each of its results is `stale` in
  `evals` and counted as `stale`, not as its status, in `status` and `node`.
  A stale result never makes a node pass, and one whose status was `fail` is
  also counted in `stale_fail`, so a failure is not lost when the graph
  changes; it still does not make the node `fail`. The same happens when the graph
  changes after the results were loaded: `stale` is decided when a query runs.
- **Questions are not in the hash**, open or answered, as drops and proposals
  are not: nothing is built from them. Versions before this one kept questions in
  it, so the results loaded for a graph that has a question are stale once:
  write the eval data file again and run it.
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

### Evals that name a command

[`forma units`](#forma-units) says of each eval how it is run. It is a command
when commands that succeed are all it claims: every `then` line of an accept
line, or the whole text of another eval, reads

```
`go test ./...` succeeds
```

The command is split at spaces and is for running without a shell, so one that
holds a quote, a pipe, a redirect, `$` or a pattern is not run and its eval is
skipped. A budget that names no command is skipped: nothing measures it. Every
other eval is for a judge that reads the code. A contract is always judged. An
accept line of a feature whose units are in more than one repository is skipped:
no build has their code in one place. Forma runs no command.

## Specs and the build plan

Two commands project the graph into what a builder reads: one spec per
component, and the order to build the components in. They write into
`generated/` in the project folder, beside `graph/` and `.forma/`, never in the
graph folder. Naming the project folder and naming `graph/` give the same
files. Neither command reads code, calls a model or opens the view: both read
the node folders, refuse a graph with lint errors as `forma view` does (the
problems on the error stream, nothing written, exit 1), and write each file
through a temporary file and a rename. A projection is never edited by hand: a
wrong one is fixed in the graph and generated again. Warnings do not stop
either command.

### Units

A *unit* is one node of kind `service`, `library`, `data-model` or
`command-line`. A node with nodes under it is a unit, and so is each node
under it; its unit covers its own manifest and not the nodes under it. A
parked node, by its own status or by a node above it, is no unit. A
`system`, the product and an `outside` node are not units, because nothing of them is built
here. A feature is not a unit either: it becomes one *change* to each unit in
its `requires` lines, however many lines name that unit, and a feature that
requires no unit makes no change. A decision, a proposal and a question are
not built.

### `forma spec [--commit [--json] [--git <json>]] [dir]`

Writes `generated/specs/<dotted-name>.md` for every unit, such as
`generated/specs/lending.loans.md`, and prints how many it wrote and how many
changed. A file whose bytes would not change is left alone. It removes the
`.md` files in `generated/specs/` that no unit owns, such as the spec of a
node that was renamed or deleted, and lists them; other files there stay. The
same graph gives the same bytes: a spec holds no time and no hash of the graph,
so a change to the graph changes only the specs it is about.

`--commit`, for the graph of a [project folder](projects.md), also commits the
specs, and writes over nothing a person wrote: a spec is written or removed only
where it is missing, or holds what the program made of the graph as it stood
at one of the last commits of the graph, or at the commit that last set the file.
Any other is left as it is and named, and so is a spec of which you staged a
version and did not commit it. Specs are made from the committed design alone:
while edits of the graph that no commit holds would change them, it writes none,
names what is not committed and exits 1. So it does while a merge, a cherry-pick
or a revert is in progress. `--json` answers with `written`, `removed`, `left`
and, when it made one, `commit`. Intake and queue run it in a project folder.

A spec holds, in this order:

| Section | Holds |
|---|---|
| Node | Name, full ID, short ID, kind, system, the node it is under, class, state and whether it is flagged |
| Intent, Pattern | The intent. The pattern's name and version as a reference only: patterns live in another repository and the program does not read them yet, which the spec says in one line |
| Owns, Invariants, Exposes, Entities | The node's own entries. Each `exposes` with its promises, budgets, `takes`, `gives` and `fails`; entities only for a data model |
| Evals | The eval rows of the node by their IDs (invariants, promises, budgets, accept lines and contracts), then the accept lines of each feature that lands on it, attributed to the feature. A feature's invariants are not the unit's evals |
| Features landing here | Each feature that requires the unit, with what it uses of it |
| Decisions | The accepted decisions about the node, the nodes it is under and its system, with their prose, each from its prose file, as binding. A superseded decision is not given |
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
  "graph": "<hash of the graph files, drops, proposals and questions left out>",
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

### `forma green [--json] [dir] [node]`

Says whether a cluster, a node and all under it (for a feature, the units it
lands on too), is ready to be built from:

- `forma query gaps` finds nothing on its nodes. A gap in a file that belongs to
  no node counts for every cluster. `no-pattern` does not count: no library of
  patterns is built yet, so no node can be given one from it;
- no open question or proposal is about one of its nodes, or written in one;
- the spec of every unit in it is there and is what `forma spec` would write now.

With no node it checks the whole graph: every gap, every open question and
proposal and every unit's spec. `dir` is the current folder when it is not
given; a single argument that is a folder with a graph is `dir`, and any other
is a node.

It is a mechanical check. The judged gaps, which the `gap-check` skill finds, are
not part of it. It exits 0 when green, 1 when not, listing what is missing, and 2
for a node that is not there. With `--json` it writes one object, and another
program may rely on it:

```json
{
  "forma": "green",
  "version": 1,
  "node": {"id": "LIB-...", "name": "catalog.search", "kind": "library"},
  "graph": "<hash of the graph files, drops, proposals and questions left out>",
  "green": false,
  "missing": {
    "errors": [],
    "gaps": [{"file": "LIB-.../node.json", "line": 1, "col": 1, "code": "no-evals", "message": "..."}],
    "records": [{"id": "Q-...", "name": "reminder-timing", "kind": "question"}],
    "specs": [{"unit": "catalog.search", "path": "generated/specs/catalog.search.md", "state": "stale"}]
  },
  "judged_gaps": "not checked"
}
```

Every list is there, empty when nothing is missing. `state` is `missing` or
`stale`. For the whole graph `node` is null. A graph with lint errors is not
green: `errors` holds them, `node` is null and `graph` is empty.

## Changing a graph

Two commands help with a change to the graph files. Neither calls a model,
and neither writes anything under `generated/` or `.forma/`. Only `forma
record --since` runs another program: `git`, to read the graph at a commit.

### `forma impact [dir] <base> [--json]`

Compares the graph of the project (`dir`, or the current folder) with the graph
of `base`, a folder laid out as a project folder is (a `graph/` folder of node
folders, or that folder itself), and reports what the difference touches. The
command does not take a git ref: to compare with an earlier commit, put that
commit's graph files in a folder first (`git worktree add` or `git archive`
do). It reads both graphs, refuses one with lint errors as `forma view` does
(the problems on the error stream, exit 1, naming which graph it is) and exits
2 if either folder has no graph. It also exits 1, printing the clash and "the
impact is not reported", when two units in either graph have names that are
equal ignoring case. Otherwise it exits 0, whether or not the graphs differ.

The report lists, each sorted so that the same two graphs give the same text:

- **Nodes added, removed and changed**, by ID, kind and dotted name. Nodes are
  matched by ID. A node is changed when anything in its folder differs
  (the manifest or a file it lists, except names that start with a dot) or its
  full name does. The nodes under it are nodes of their own and do not change
  it, but a change to the manifest's bytes counts, spacing included.
- **Units gone stale** (see [Units](#units)). A unit goes stale when it is
  added, removed or changed, when a feature that lands on it is, when a
  decision that binds it is added, changed, superseded or removed, when a node
  it requires is parked or unparked, or when a node under it that is neither a
  unit nor a record is. Every unit that
  requires a stale unit then goes stale too, through however many `requires`
  lines, the same lines `forma plan` orders the build by. A proposal or a
  question is not built, so a change to one makes no unit stale, and a parked
  node is no unit, so a change to it makes none stale.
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

### `forma drop [--commit] [--name <name>] [--product <name>] [dir] <file | ->`

Puts a text in the project's inbox: a brain dump, a conversation, a file. The
text is kept byte for byte and is never edited. With `-` it is read from the
standard input.

```
$ forma drop night-walk.txt
night-walk: new (graph/DROP-01a2a0c1-5b0e-7c11-9d52-6f0f4be1a7c3)
```

A drop is a node of kind `drop` under the product, with the text as its one
prose file and the text's `sha256` in its manifest. An edited text fails lint
(`edited-drop`): put it back, or add a new drop. Git can rewrite line endings
on checkout, which edits the text too; `graph/DROP-*/text.md -text` in
`.gitattributes` prevents it.

The drop is named after the file, with a number when the name is taken, or with
`--name`. Text from the standard input is named after the end of its ID.
A text that is empty or not UTF-8 is refused. Errors elsewhere in the graph do
not stop a drop.

A project with no graph starts with its first drop: `--product` gives the
product's name, and the program makes `graph/` with a product node of that name
and the drop. Without `--product` it refuses, and with it a project that has a
`graph/` folder is refused.

```
$ forma drop --product "Media Vault" notes.txt
Media Vault: started (graph)
notes: new (graph/DROP-01a2a0c1-5b0e-7c11-9d52-6f0f4be1a7c3)
```

A drop is `new`, `processed` or `set-aside`. `forma query inbox` lists them all, and
`forma record <drop> set-aside` puts one away. `forma propose --from <drop>`
makes one `processed`, and sending that proposal back makes it `new` again.
A drop makes nothing stale: no unit, no result of a runner and no build plan
changes. The page of `forma serve` does not show it.

`--commit`, for the graph of a [project folder](projects.md), commits the drop
alone. With `--name`, a new drop of that name and text that is there is
committed and is the answer, so the command can be run again after it was
stopped.

### `forma ask [--commit] [--json] [dir] <file | ->`

Adds one open question to the graph. The input is one JSON object, read from a
file or, with `-`, from the standard input:

```json
{
  "name": "zero-length",
  "text": "What is the direction of a zero vector?",
  "about": ["engine.math.vector"],
  "options": ["It has none.", "It points up."],
  "recommend": "It has none.",
  "undo": "cheap"
}
```

| Key | Needed | What it is |
|---|---|---|
| `about` | yes | At least one node, each by its full name or an ending of its ID |
| `options` | yes | At least one answer, none twice |
| `undo` | yes | `cheap`, `costly` or `one-way` |
| `name` | no | The question's name; without it, `question-` and the end of its ID |
| `text` | no | The prose, kept byte for byte in `text.md` |
| `recommend` | no | A recommendation |

```
$ forma ask question.json
zero-length: open (graph/Q-01a2a4d0-77a1-7e02-9b1c-2f5d0c9be114)
```

The question is a new node folder under the product, as a drop and a proposal
are. No other node changes. It is listed by `forma query queue` and
`forma query record`, `forma green` is not green for a node it is about, and
[`forma record --answer`](#forma-record---by-ref---answer-option---notes-text---if-hash-hash---commit-dir-ref-status) answers it. It
makes no unit stale. The spec of a unit it is about, and of the units under
such a node, lists it under Not decided, so that spec is stale until
[`forma spec`](#forma-spec---commit---json---git-json-dir) runs; one written while the question is open is
stale again once it is answered. No question is part of the
[graph's hash](#forma-results-dir-file), so results loaded before one is asked or
answered stay current. The command does not commit, in a project folder either.

Asked again with the same content, it gives the question that is there and adds
none, also when that one is answered by now or stands under another node than
the product; its `name` is then the dotted one. Without a `name`, a question of
any name with that content counts, and with another `name` the same content is
another question. Newlines at the end of the text are not compared. Asks at once
wait for one another, and for `forma extract` and a `forma record` that commits
in a project folder, on the lock of Forma's home (`FORMA_HOME`). It refuses:

| `refused` | When |
|---|---|
| `input` | The input is not such an object: an unknown key, an empty value, a repeated option, a needed key that is not there |
| `about` | A name or ending finds no one node, or finds a drop or another record |
| `name` | The name is not one a node can have, or is used by something with other content |
| `graph` | The graph has lint errors, or would have them |

A refusal writes nothing, prints the reason on the error stream and exits 1.
`--json` writes `id`, `name`, `folder`, `status` (`open` or `answered`) and
`existed`, which is true when the question was there already, and for a refusal
`{"refused": "...", "why": "..."}`. Bad usage, and a folder or file that cannot
be read, exit 2.

`--commit`, for the graph of a project folder, commits the question alone, also
one that was asked before and is open and not committed. `--json` then has
`commit` when a commit was made.

### `forma propose [--base <folder>] [--from <drop>] [--undo <cost>] [dir] <changed>`

Keeps a changed copy of the graph as a proposal, for a person to accept or send
back. `<changed>` is a folder with the copy. `--base` is the graph the copy was
made from, and without it the project's graph as it is.

```
$ cp -R graph /tmp/work/graph      # then edit /tmp/work/graph
$ forma propose --name zero-vectors --undo cheap /tmp/work
zero-vectors: open (graph/PROP-01a2a4d0-77a1-7e02-9b1c-2f5d0c9be114)
to undo: cheap
nodes added (0)
...
$ forma record zero-vectors accepted
```

The proposal is a node under the product, about the nodes the change touches,
and holds:

| File | Type | What it is |
|---|---|---|
| `text.md` | `prose` | What `--text <file>` says of the change. Optional |
| `change.diff` | `change` | The difference, in the form `git diff --full-index` writes |
| `report.json` | `report` | The warnings of `forma lint` and the report of `forma impact` for the changed copy |

It adds that one node, and with `--from` marks the drop processed. It changes
nothing else, and a proposal makes nothing stale. The same change proposed twice
gives the one proposal. `--json` writes what it holds.

It refuses a copy that has lint errors or no change, one that edits a drop or
another proposal, and one that moves a status, which only `forma record` and the
author do. `--from` takes a drop that is `new`.

**The records a change settles** move with it. When a new decision `cites` an open
question, the change also marks that question `answered`, with no `answer`. When it
`supersedes` an accepted decision, the change marks that one `superseded`, and
`"superseded": true` is written on every cite of it. A record that the same change
adds stays as it is. Both moves are part of the
difference, so they happen when you accept it and not before. The report names them
under `answers` and `replaces`. It refuses when another proposal cites the replaced
decision and does not say so.

**Accept it** with `forma record <proposal> accepted`: all of the change is
applied, or none. Each file must be as it was in the base, and the result must
have no lint error. Edits elsewhere in the graph do not matter. The command
prints what the change touched. If it is cut off, run it again. In a project
folder it also makes one commit, of the files of the change and the proposal.

**Send it back** with `forma record --notes "<why>" <proposal> rejected`. The
proposal stays, with its change and the notes, and the drop it was made from is
`new` again.

`forma query record <proposal>` gives the change set as `change`: its files, its
report and whether it still `applies`. With no name, `forma query record` leaves
such proposals out, because each is judged by its own difference; `forma query
queue` lists them.

### `forma intake [dir] <drop>`

Prints, as JSON, what a model needs to work a drop into the graph with no tool of
its own: the drop's `lines`, numbered from 1; every node but the drops and the
proposals, with its `manifest` as text; the change sets from this drop that were
sent back, with their notes (`sent_back`); and `graph`, the hash of those nodes,
which, unlike the hash results carry, asking or answering a question changes.
It changes nothing.

In Forma 0.3.0 `forma intake` only prints a drop; what follows needs a release
after 0.3.0 and a Centurion newer than 0.4.0.

`forma intake` with no drop starts the
[intake loop](../../loops/README.md#the-intake-loop) on the new drops, or comes
back to the active run; `forma queue` does the same for the open questions and
proposals. Both take `--project <name, ID or folder>`, `--run <id>` and
`--stop`, and `intake` takes `--max-cost`.

`forma intake --start-input [dir]` starts nothing. It prints the input of an
intake run of `dir`, a folder (`--project` names a project), as JSON, for a
start by hand: `project` (the folder),
`forma` (the program) and, for a project folder, `git` with your git name and
email there, and not your ignore file. It exits 1 when git could not commit in
the project folder.

### `forma skill show [--json] <skill> [file]`

Prints a file of one of the plugin's skills as this program carries it:
`SKILL.md` unless a file is named, or `references/<file>` of the plugin. With
`--json`, its `content` and `sha256`. The loops read the skill they follow this
way.

### `forma propose --edits <file | -> --from <drop> [--json] [dir]`

Makes edits in a copy of the graph and keeps the result as a proposal, in one
command. The file is JSON:

```json
{
  "graph": "<the hash forma intake gave>",
  "name": "take-back-a-move",
  "text": "Players can take back the last move.",
  "undo": "cheap",
  "edits": [
    {"op": "add", "node": "@take-back", "manifest": {"kind": "feature", "name": "take-back"}, "text": "Prose."},
    {"op": "change", "node": "<ID>", "manifest": {"intent": "A new intent."}},
    {"op": "remove", "node": "<ID>"}
  ],
  "statements": [
    {"node": "@take-back", "part": "intent", "first": 1, "last": 2, "words": "take back the last move"}
  ]
}
```

A new node is named by a label that starts with `@`, which stands for its ID in
every manifest. The program writes `forma`, `version`, `id`, `status` and
`files`. A change gives whole values for the keys it changes, and `null` takes a
key away. `manifest` may also be the JSON as text.

The proposal's report lists every part of a node that the change adds, edits or
takes away (`items`): the node itself, a key, or an entry of a list. Each is
marked:

- `stated`, when a statement names it, with the lines of the drop and their
  words, which the program looks for in those lines;
- `inferred` otherwise.

An item that a build can be held to, an accept line, an invariant or an exposed
term with a promise or a budget, has `check` set, and `unchecked` names the nodes
the edits add, or leave, with none (`no-evals`). A statement on a whole key
states no check: one on its entry does. A removed check has no entry to name, so
a key states it only where that removal is all the change does to the key.

The marks are in the report and not in the nodes. Lines of the drop that no
stated part names are listed on it as `unplaced`, also a line that only a
statement names which states nothing.

It refuses what `forma propose` refuses, words that are not in their lines, a
statement about a part that did not change, and a new decision that no passage
states. It also refuses when the graph is no longer the one the edits were made
for. With `--json` a refusal is `{"refused": "edits" | "graph-changed", "why": "..."}`.
The same edits given again answer with the proposal they made.

### `forma record [--by <ref>] [--answer <option>] [--notes <text>] [--if-hash <hash>] [--commit] [dir] <ref> <status>`

Moves a record to another status by rewriting its `status` in its
`node.json`. `ref` is a name or an ID ending, as `forma id` takes. The moves are
the only ones the program makes, and any other is refused:

| Kind | Moves |
|---|---|
| `question` | `open` to `answered` |
| `proposal` | `open` to `accepted`, which applies the change set it holds, or `rejected` |
| `decision` | `accepted` to `superseded` |
| `drop` | `new` to `set-aside`, and back. Sending back the change set made from it moves it from `processed` to `new` |

It refuses a node that is not a record, a status the record's kind does not
take from its present status, and a graph with lint errors. A refusal prints
the reason on the error stream, exits 1 and leaves every file as it was.

For a decision moved with `--by` the program also writes `supersededBy` with
the ID of the decision that replaces it, right after `about`. Records that
cite the decision say so with `"superseded": true` on the cite, or the move is
refused and nothing changes.

Every other byte of the file stays as it was: the status is the one value
rewritten, in quotes, beside the `supersededBy`, `answer` or `notes` that `--by`,
`--answer` or `--notes` adds. After the write the program reads the
graph again, and if the move left it with errors it puts the old file back and
says so. It does not commit: the person commits. The exceptions are in a
[project folder](projects.md#commits-in-a-project-folder): an accepted change,
which Forma commits itself, and a move with `--commit`, which commits the
record's own files and no other.

A decision that becomes `superseded` needs a `supersededBy`, which lint
requires. `--by <ref>` names the decision that replaces it. Records that cite
the decision must say so (`"superseded": true` on the cite, see
[Records](#records-status-and-staleness)); give them that first, or the move
is refused with the `uncited-supersede` errors and nothing changes.

```
$ forma record engine.table-allocator answered
engine.table-allocator: open -> answered (graph/Q-01a27f55-3574-7406-b795-240fc5787d24/node.json)
```

With `--answer` a question moved to `answered` also holds the option chosen: the
program writes it as `answer`, after `recommend`, and refuses one that is not
in the question's `options` word for word. An answer changes no unit and is not
in a generated spec: a choice a builder must follow is a decision.

With `--if-hash` the record is moved only while it has that hash, the one
`forma query record` gave when it was read. Otherwise the command exits 1 and
changes nothing, so a program does not settle a record after it, a node it is
about or a decision that binds it changed from what a person saw.

In a project folder, accepting a change set also commits it: the files of the
change and the proposal's own, each named, whatever an ignore file says of them,
and no other file. An edit of your own that was not committed in one of those
files goes into that commit; `git show` shows it. The `processed` status of the
drop is not committed. While a merge, a cherry-pick or a revert is in progress,
no record is moved and committed: nothing changes. When git fails after the
change is applied, the command exits non-zero and says `applied and not
committed`. Run it again once git works. On a proposal
that is accepted already it goes by the content the change recorded for each
file: what the last commit holds is done, and what only the disk holds is
committed. If any file is neither, for example because you edited it since or a
later commit changed it, the command names it, commits nothing and exits
non-zero.

Two flags are for the steps of a [loop](../../loops/README.md#the-intake-loop),
which have no home of the person's. `--git <json>` gives the person's git
settings by folder, as `forma intake --start-input` prints them, for the commit.
`forma record --ready [--git <json>] [dir]` moves nothing: in a project folder
it exits 1 when git could not commit an accepted change there, and it asks
nothing of git for any other graph.

### `forma record --since <commit> [--json] [dir]`

Lists the records whose status changed since a commit, so a reviewer of a graph
change sees which decisions, questions and proposals moved without reading the
`node.json` of each. It writes nothing and moves no status: it takes no `ref`
and `status`, and no `--by`, `--answer` or `--if-hash`.

The program reads the graph as git holds it at `<commit>` (any name git
resolves: a hash, a tag, `HEAD~3`, `origin/main`) and compares its records by
ID with the graph in the working tree, so an uncommitted status change is
listed too. `dir` is the project, as for the other commands, and may be a
folder inside the repository. A row is one record, in the order of the graph:

- a record in both graphs with a different status is `changed`, with its old
  and new status;
- a record only in the working tree is `added`, with its status;
- a record only at the commit is `removed`, with the status it had.

Every record is listed, whatever the status of the node it is nested under, a
parked one included. A record that was only renamed, or whose file changed
otherwise, is not listed. A graph that did not exist at the commit has every
record added.

```
$ forma record --since main~3
Q-01a27f55-3574-7406-b795-240fc5787d24  engine.table-allocator  open -> answered
ADR-01a27f55-3574-7409-8c4e-1f0a0f4a2b11  engine.pooled-storage  added: accepted
```

With `--json` the same rows are written as one object: `version`, `since` (the
commit as named), `commit` (the hash it names) and `records`, a list that is
empty when nothing moved. Each row has `id`, `kind`, `name` (the full dotted
name), `change` (`changed`, `added` or `removed`) and `old` and `new`, which a
row leaves out when it has no such status.

```json
{"version": 1, "since": "main~3", "commit": "<hash>", "records": [
  {"id": "Q-...", "kind": "question", "name": "engine.table-allocator", "change": "changed", "old": "open", "new": "answered"}
]}
```

The lint state of either graph does not matter: a graph with lint errors, a
dangling `requires` for one, is compared like any other. It fails, naming the
cause, outside a git repository, for a commit git does not know, when `git` is
not installed, when there is no graph in the project, and when the node files
of a graph cannot be read (a manifest that does not parse or break its schema,
a folder not named by its ID: records would be left out without a word). That
failure names which graph it is, the one in the working tree or the one at the
commit, and prints the problems as `forma lint` does. Exit 1 is a graph whose
node files cannot be read; exit 2 is any other failure.

## Drawing a graph from code

The [extract workflow](../../loops/README.md#extract) draws the graph of a
project from its repositories. [`forma extract`](../../loops/README.md#run-it)
starts it and shows it; the workflow uses two more commands:

| Command | What it does |
|---|---|
| `forma workflows [--json]` | Writes `$FORMA_HOME/workflows`, which Centurion loads, and prints its path, the workflows' versions and the `config.toml` lines; `--json` gives [the folder and each file's hash](#forma-workflows---json) |
| `forma extract-step facts\|select\|task\|check\|apply <project>` | The steps of a run; each answers one JSON object, and a refusal is an answer with `refused` and `why` |

`apply` refuses a graph with changes that are not committed, and a reply drawn
from other commits or another graph. It applies a change set and commits it. The
proposal's report keeps what was added, so an `apply` that was cut off and is run
again answers the same.

A node drawn from code says in `from` which code it came from: the repository's
name, the paths in it (`.` is the whole repository) and the revision, with `; `
between repositories:

```
orders:store, cmd/ordersd @ <commit>; till:. @ <commit>
```

An architecture node drawn this way has `"state": "kept"`. A feature takes no
`state`.

### `forma workflows --json`

```json
{
  "path": "/home/you/.forma/workflows",
  "prefix": "forma",
  "workflows": [
    {
      "name": "forma/extract",
      "version": 162884095060417,
      "files": [
        {"path": "bundle.json", "sha256": "<64 hex>"},
        {"path": "extract.lua", "sha256": "<64 hex>"}
      ]
    }
  ]
}
```

`workflows` lists every workflow of the folder, `extract` first. `files` lists
what Forma wrote into that workflow's folder, `<path>/<name without forma/>`:
each `path` under it, in order, with the SHA-256 of the bytes Forma wrote, taken
before they reach the disk and not read back. A file whose hash differs was
changed since.

`files` does not cover what somebody added, neither a file in a workflow's
folder nor a folder of its own, and it does not list the folder's own
`workflows.json`. Forma leaves what was added where it is, and Centurion counts
a file in a workflow's folder as part of that workflow. To check the whole of a
folder, require that it holds the listed files and no other.

## Building from a design

Forma runs no build: it runs no code of a project and commits to no code
repository. A builder is a program that does. This section is what it reads,
what it writes and what Forma reads back.

1. [`forma green`](#forma-green---json-dir-node) says whether a part of the
   design is ready.
2. [`forma units`](#forma-units) gives the units, their specs and evals, and
   what is built.
3. The builder [commits each unit](#the-commit-of-a-built-unit) it built.
4. [`forma results`](#forma-results-dir-file) loads what the evals gave.

### `forma units`

```
forma units [--node NODE] [--at NAME=COMMIT]... [--spec UNIT]... <project>
```

`<project>` is the ID or name of a [project](projects.md). The command writes one
JSON object and changes nothing in the graph or a repository.

| Flag | Holds |
|---|---|
| `--node` | Select the units of this node or cluster, and all they require. Without it, all |
| `--at` | Read what is built in the repository `NAME` from the history of `COMMIT`, not from `base`. Once for each repository |
| `--spec` | Give the spec of this unit. Repeat it for several |

| Field | Holds |
|---|---|
| `forma`, `version` | `"units"` and `1` |
| `project` | `id`, `name` and `folder` |
| `graph` | The hash of the graph, as in the eval data file and a results file |
| `committed` | Whether every change of the graph is committed, as `git` answers you: your settings, such as a global ignore file, apply |
| `repositories` | Each repository of the project: `name`; `path`, empty when it is not on this machine; `head`; `base`, the commit a build starts from; `from`, the build branch that commit is of, or empty; `left`, the latest build branch when it is not merged and `base` is not of it, or empty; `last`, the highest number of a build branch, or 0; `problem`, only of one that [cannot be built from](#a-repository-that-cannot-be-read). Of a repository that is not here all but `name` and `path` are empty |
| `units` | All units of the graph, each after those it waits on |
| `selected` | The names of the units of `--node` and all they require; without `--node`, of every unit |
| `unowned` | The IDs of the evals of nodes that are no unit, which no build runs |
| `results` | The [results file](#forma-results-dir-file) loaded now, or null |

A unit has `unit` (its dotted name), `id`, `key`, `repository`, `path` and
`language` (from [`placement.json`](#placementjson), else empty), `waits` (the
units it requires), `covers` (the units whose code its evals are about, beside
its own), `evals`, `shared`, `spec` (only the unit `--spec` names) and `built`.

- **`key`** changes when the unit must be built again: with its spec apart from
  what is not decided, with where it is placed, and with the key of a unit it
  requires.
- **An eval** has every field of [the eval data file](#forma-evals-dir), and
  `method` (`command`, `judge` or `skip`), `commands` (each a list of words),
  `why` (of one that is skipped) and `needs`: the other units an accept line of a
  feature is about. It can be run only when they are built.
- **`shared`** holds the accept lines of a feature the unit lands on that are
  another unit's. A build of this unit runs one when all else it needs is built.
- **`built`** has `state`, and of the latest commit that built the unit:
  `commit`, `amended`, `files`, `read`, `undone` and `results`.

| `built.state` | Means |
|---|---|
| `built` | A commit built the unit with the `key` it has now, and its code is there |
| `changed` | It was built with another key |
| `undone` | It was built with this key, and a file a build added or changed was removed or put back since. `undone` names those files |
| `never` | No commit in the history built it |
| `unknown` | It cannot be told: its repository is not on this machine or [cannot be read](#a-repository-that-cannot-be-read), or the unit is placed in none. The rest of `built` is empty |

A command that stops passing does not by itself make a unit stale. A file that
was gone already when the unit was last built is not held against it.

It refuses with `{"forma":"units","version":1,"refused":...,"why":...}` and exit
code 1: `graph` (it does not load), `node` (there is none, or it has no unit),
`plan` (units cannot be ordered, as when they require each other in a ring) and
`repositories`, which is about `--at` alone: its repository is not on this
machine, or has no such commit. Bad usage and I/O errors exit 2 with text on
standard error.

### A repository that cannot be read

A repository that is here and cannot be built from has a `problem`, one line
that says why: it has no commit, git cannot read it, or its history is cut
short, as in a shallow clone, which `git fetch --unshallow` in it mends. A
shallow clone does not show all that was built, so what it does show is not
read. Its `head`, `base`, `from` and `left` are empty, and `last` is given when
it can be read.

That refuses nothing. The units of such a repository, of one that is not on
this machine and of none are `unknown`, neither built nor never built. A
builder stops when a unit it is to build, or one that unit waits on, is
`unknown`, and not otherwise.

### The commit of a built unit

A builder commits to branches named `forma/build-<n>`, numbered over all
repositories of the project. Each unit that is built is one commit, also when it
changes nothing: the commit is what says the unit is built. Its message is

```text
Build: <unit>

Forma-Unit: <unit ID>
Forma-Key: <key>
Forma-Tree: <tree the commit was made of>
Forma-Eval: <eval ID> <pass|skip>      (one line each)
Forma-Judged: "<quoted file name>"     (one line each, sorted, no doubles)
Forma-Finding: "<quoted text>"         (of a fix commit, one line each)
```

A fix commit answers one or more findings of a review of the build, and has a
`Forma-Finding` line for each, its text quoted as a Go string. It is otherwise a
commit of a unit like any other, with the unit's key, its tree and a line for
every eval, also those not run again. Forma skips the line, and `forma units`
does not give it.

A `Forma-Judged` name is a file the judge was given, quoted as a Go string.
[testdata/contract/](../../testdata/contract/) holds such a message and the
`forma units` answer to it; a builder can test against them.

Forma finds these commits by the `Forma-Unit:` line in the history it reads, and
takes the latest of each unit. A commit whose tree is not `Forma-Tree`, as after
an amend or a rebase onto other code, is `amended`: the unit still counts as
built, and what passed of it should not be taken to hold. Merge a build branch;
do not squash it, or most or all units of it are read as not built.

The next build starts from the latest build branch that holds all that is checked
out, else from `HEAD`.

### Loading what was found

A builder writes a whole [results file](#forma-results-dir-file), because a load
replaces the last. It names itself in `runner` and takes `graph` from the answer.

- A `pass` is only of code that is there: of a command that ran on it, or of a
  judge while what it judged is unchanged. `built.files` and `built.read` say
  what that code was.
- When `results` has the same `graph`, keep of it each result the builder has
  nothing to say of, apart from a `pass` it loaded itself before. Keep a `pass`
  or `fail` of an eval whose method is `skip`: another runner found it.
- An eval in `unowned`, and one that is skipped, is `skip`, unless `results`,
  of the same `graph`, has a `pass` or `fail` of it from another runner, which is
  kept.
- An eval ID appears once. An accept line can have a result from several
  units: a `fail` wins over a `pass`, and a `pass` over a `skip`.

## Skills that change a graph

The plugin has five skills that write the files above, so that nobody has to
write manifests by hand: `author` (a dictated description in, a rough graph out),
`gap-check` (the gaps of `forma query gaps` and three judgments, each as an
edit), `steer` (a requested change as edits), `architect` (a walk through the
graph with the author, one node at a time, that drafts what they agree and,
with no author to answer, records each stop as a question) and `capture` (a
saved run or code worth keeping drafted as a decision, a data model or a
signature, each with `from`, or as a pattern folder). Each edits the node folders in
`graph/` in place, runs `forma fmt` and `forma lint`, moves a record's status
only with `forma record`, and reports `forma impact` against a copy of the
graph it started from. Its work is an ordinary diff: read it, then accept,
correct or reject it. A sixth, `shape-check`, edits nothing: it returns the rows
of `forma query shape` as the program gave them and four judged findings
(`layering`, `duplicate`, `misplaced` and `lopsided`), each with a request to
give `steer`. A
seventh, `queue`, briefs and groups the open questions and proposals and moves
the status of the ones you decided; the [queue loop](../../loops/README.md)
drives it in Centurion. The skills are in
[plugins/forma/skills/](../../plugins/forma/skills/) and are checked by the
[evals](../../evals/README.md).
