# Intent maps and the forma program

An intent map states what a system does and where its internal boundaries
lie. It is written in KDL version 2 and names no language or platform.
Anything it does not declare is forbidden. A target profile carries the
platform, and an atlas lists the systems of a project. The design and the
requirements live in the products repository: Forma's PRD, R23 to R31.

The `forma` program does the deterministic work. It never calls a model.

## Build

```sh
make build        # bin/forma, static, no cgo
make test         # package checks, gofmt, go vet, go test
```

## Layout of a system

```text
tic-tac-toe/
├── intent/          the map: one system node and its features, in any files
│   ├── map.kdl
│   └── features.kdl
└── targets/         one target profile per file
    ├── terminal-c.kdl
    └── web.kdl
```

A project of several systems has an `atlas.kdl` at its root, and each system
lives in the folder its `at=` names. Every command also takes the files
directly: `--map <folder>`, `--target <file>` (repeatable) and
`--atlas <file>`. A command that works on one system (`partition`,
`project`, `check`, `status` and the others) takes that system's folder
with `--atlas`, as in `forma project game --atlas atlas.kdl --shape
spec-kit`: every system is read, the calls into other systems are checked,
and a spec shows each call into another system with that system's
signature. Without the atlas, such a call is a warning, `unchecked-call`.

## Commands

| Command | Does |
|---|---|
| `forma validate [dir]` | Parses the atlas, the map and the targets and reports every problem as `file:line:column: severity: message [code]`, then lists every parked feature with its place. `--json` writes the same as JSON; `--watch` checks again on every save. |
| `forma fmt [file-or-dir...]` | Rewrites source files in one layout (one node to a line, four-space indents) that keeps comments and parked nodes, and gives each rule with no id the next free one: `place-mark.4`, `rules.inv2`, `check-word.q1`. `--check` writes nothing and exits 1 if a file would change. |

| `forma partition [dir] [--for <target>]` | Cuts one target into units of work, orders them by their `needs`, and writes `partition/<target>.kdl`. Writes a prompt bundle for each unit that still needs cases, and merges the cases the case writer wrote. `--check` writes nothing and exits 1 if the file is missing or out of date. |
| `forma project [dir] --shape <name> [--for <target>]` | Writes one spec per unit in a spec shape, from a fresh partition: every binary slot filled by the program, every model slot from the prose cache or marked pending, a prompt bundle for the spec writer, and `forma.lock`. Refuses a draft map, a stale partition and a shape whose manifest is not valid. |
| `forma check [dir] --code <folder> [--for <target>]` | Reads the source tree in the target's language, or for a target of several units in each unit's language (C and C++, TypeScript and JavaScript, Go), maps each file to a domain by the target's paths, and reports every import from one domain into another that has no `uses` line (`undeclared-import`), any import made by the shared terms, and any import from one unit into another (`cross-unit-import`): units meet over a crossing's transport, never by an import. Records the public surface of each frozen interface's domain in `partition/<target>.frozen.kdl` the first time, and from then on reports a change to it (`frozen-changed`); `--freeze` records it again. `--json`. In a folder that holds `graph/atlas.kdl` the command is the graph's structure check instead; see the [graph guide](graph.md#placement-and-the-structure-check). |
| `forma diagram [dir] [--of domains\|features] [--format mermaid\|dot]` | Draws the domains by level, highest first, with their `uses` lines, or the features with their `needs`, parked ones dashed. `--for <target>` adds its features; `--code <folder>` draws the imports found in code over the domain graph, undeclared ones in red. When the folder holds `graph/atlas.kdl`, it draws the architecture graph instead: one node of it as a Mermaid flowchart, as the [graph guide](graph.md#views-and-diagrams) describes. |
| `forma status [dir]` | Lists what is out of date for each target: a missing or stale partition, units with missing or stale cases, units whose spec no longer matches their inputs, units added or removed since a projection, prose slots still pending, and generated files that were edited or deleted. Exits 1 if anything is out of date; cases and prose that only wait on a model do not count. `--json`. |
| `forma graph [dir] [--out <file>]` | Writes the systems, their domains, interfaces, rules and features, each target's units in build order with `current`, `stale` or `new`, and the validation problems, as one JSON document (`"forma": "graph"`, `"version": 1`). The viewer reads only this. |
| `forma diff [dir] (--from <folder> \| --rev <git revision> \| --empty)` | Compares the map with an earlier one, node by node (`added`, `removed`, `changed`, `parked`, `unparked`), classifies each change as a major, minor or patch bump by what the system exports, and lists the units of each target the change touches. `--json`. |
| `forma trace [dir] <rule id>... [--code <folder>] [--for <target>]` | Prints each rule, where it is written, the units that cover it, the lines of the generated specs that carry its id, and the lines of test files under `--code` that name it. `--missing` lists the rules no test names and exits 1 if there are any. `--for` keeps the map's rules and that target's own features, leaving out other targets'. |
| `forma extract --code <folder> --language <lang> [--under <folder>] [--by folder\|file] [--target <file>]` | Drafts a map from the import graph: one domain per folder under `--under`, or with `--by file` per source file directly under it, for a flat tree (or per placement of `--target`), `uses` lines from imports, and levels from the longest import chain, lowest first. Imports that form a cycle are written as findings. The draft starts with `draft`, so `forma project` refuses it until a person has written the features, terms and policies. |
| `forma score [dir] --shape <name> --run code=<folder>,results=<junit.xml>[,tokens=N][,seconds=S]...` | Reports the six measures for each run of a build from one projection: the share of must rules that a passing test names, boundary violations and frozen changes in its code, the lines of the spec, the tokens and seconds the build loop reports, and, with more than one run, the spread of each. `--json`. |

Exit codes: 0 success, 1 problems found or a check failed, 2 bad usage or a
file that could not be read or written.

`forma fmt` also formats the files of an architecture graph, and `forma
diagram` draws the architecture graph when the folder holds `graph/atlas.kdl`;
see the [graph guide](graph.md), which also covers `forma lint`, `forma id`,
`forma view`, `forma query`, `forma note`, `forma evals`, `forma results`,
`forma render` and `forma diagram`.

## What validate checks

Every node and property against the vocabulary, then the rules of the map:

| Code | Problem |
|---|---|
| `syntax` | The file is not KDL version 2 |
| `unknown-node`, `unknown-property` | Not in the vocabulary, at that place |
| `missing-id`, `duplicate-id` | An `accept`, `invariant`, `quality`, `must` or `never` with no id, or an id used twice (parked features keep theirs) |
| `unknown-domain` | A `uses`, `in`, `touches`, `enters` or `applies` that names no declared domain |
| `upward-uses`, `uses-cycle` | A domain that uses one on a higher level, or a cycle of uses lines on one level |
| `undeclared-uses` | A call or a `touches` that crosses into a domain with no `uses` line for it, or a target crossing the map does not declare |
| `unknown-operation`, `unknown-interface` | A call to an operation no domain exposes, an `implements` line naming an operation the feature's own domain does not expose, or a `frozen` interface that does not exist |
| `duplicate-implementer` | Two features that `implement` the same operation |
| `undeclared-term` | An operation or an export that mentions a term the system does not declare |
| `missing-feature`, `needs-parked`, `needs-cycle` | A `needs` line that points at nothing, at a parked feature, or round a cycle |
| `target-adds-domain`, `unplaced-domain`, `missing-path` | A target that places or uses a domain the map lacks, or leaves one without a path |
| `unknown-resource`, `unused-resource` | A `depends` or `bind` on an undeclared resource, or a resource nothing depends on |
| `quality-incomplete` | A quality requirement without both `measure` and `limit` |
| `rule-at`, `priority`, `entry`, `unknown-level` | A rule placed in a domain the feature does not touch, or a property with a value outside its set |
| `undeclared-requires`, `not-exported` | With an atlas: a `requires` line the atlas does not declare, or a call into another system that it does not export |
| `draft` (warning) | The map still carries its `draft` marker |
| `serial-entry` (warning) | A serial domain that more than one actor enters |
| `unimplemented-operation` (warning) | A feature calls an operation of a domain that has features, its own included, and no feature of that domain `implements` it; naming `domain.operation` |

## The partition

A unit is one feature in one domain. A feature that `touches` other
domains gets one more unit per touched domain, named `<feature>/<domain>`.
A domain with an interface and no feature `in` it gets an interface unit,
named for the domain, that implements all its operations; a feature that
only touches the domain does not implement them. A feature says which
operations of its own domain it provides with `implements "<operation>"`;
each operation has at most one implementer. Each unit:

- `path`: the one folder it may change, from the target's layout;
- `needs`: the units of the features its feature needs; for each operation
  its feature calls in another domain, that domain's interface unit if it
  has one, else the unit of the feature that `implements` the operation,
  else every feature unit of that domain; and for a touched domain's unit
  the owner's unit and the touched domain's interface unit, if it has one.
  Each name is listed once;
- `implements`: for an interface unit, every operation of its domain; for
  a feature's unit, the operations its feature implements, written
  `domain.operation`; and `calls`;
- `covers`: its feature's rules for its domain, the domain's quality
  requirements, and every policy line that applies to the domain;
- `invariant`: every invariant of its domain;
- `inputs`: the hash of the rules and invariants its cases are written
  from and, for a feature's unit, its `implements` line;
- `case` nodes, from the case writer.

The fallback to every feature unit of the called domain keeps the order
valid but coarse: when the features of two domains call each other's
operations in opposite directions, `forma partition` reports a cycle among
the units' needs, and an `implements` line on the feature that provides
the operation resolves it.

Units come out in source order (interface units first, then the map's
features, then the target's), moved only as far as their `needs` require.
The partition node's `inputs` is the hash of the map files and the target
in KDL's canonical form: a comment or a change of layout leaves it alone,
and `forma validate` reports a partition whose inputs changed as
`stale-partition`.

### Cases

The program never writes a case. For each unit with rules and no current
cases, it writes `partition/<target>.prompts/<unit>.md`: the unit's rules,
invariants and the system's terms, and the exact file to write,
`partition/<target>.cases/<unit>.kdl`, with the unit's `inputs` hash. The
next `forma partition` merges that file if its hash still matches, and
rejects a case whose `rule=` the unit does not cover (`invented-case`), a
case without `when` and `then`, and a rule with no case (`uncased-rule`).
Cases written for rules that have since changed are `stale` and are not
merged.

### Not yet decided

- **Policies on every unit.** A policy that applies to `all` is in the
  `covers` of every unit, including ones it has no bearing on, such as
  `board` for `rejections.1`. Also an open question.

## Shapes and projection

A shape is a folder: a manifest, `shape.kdl`, the Go templates it names,
and `prose.md`, which says what a model writes for each model slot. A
shipped shape keeps its projection in its skill folder
(`plugins/forma/skills/spec-kit/projection/`); a shape that is only
projected lives in `shapes/` (`shapes/openspec/`). Both are built into the
program; `--shape <folder>` projects with any other.

```kdl
shape "spec-kit" version="1" {
    grain "unit"
    file "spec.md" template="spec.md.tmpl" {
        slot "scope" from="unit.path" fill="binary"
        slot "summary" fill="model"
    }
    // ...
    overflow "appendix"
}
```

- `grain "unit"` writes every file once per unit, in `<unit>/`.
  `grain "change"` writes one change folder; a file with `each="unit"` and
  `{unit}` in its path is written once per unit inside it. Until `forma
  diff` exists, a change compares with the empty map, so every requirement
  is added.
- A `binary` slot is filled by the program from its `from=` sources:
  `unit.path`, `unit.needs`, `unit.implements`, `unit.calls`, `unit.covers`,
  `unit.cases`, `unit.requirements`, `unit.invariants`, `unit.quality`,
  `target`, `system.terms`, `system.policies`. In the `checks` slot, cases
  and invariants are written as the list of tests that end the work.
- A `model` slot is prose the spec writer writes.
- `overflow` names a last section that takes what no slot draws, such as
  the units a unit is built after.

The manifest is rejected if it lacks one of the five required slots,
`scope`, `interfaces`, `rules`, `approach` and `checks`; if `rules` or
`checks` is a model slot; if a template never places one of its slots; or
if a model slot has no section in `prose.md`.

Every slot in a generated file is wrapped in `<!-- forma:slot <name> -->`
and `<!-- /forma:slot -->`, so its origin can be found. The default output
folder is `<system>/specs/<target>/<shape>/`, with `system.md` for the
terms and policies every unit shares.

### Prose and the lock file

For each model slot, `forma project` hashes what the prose is written
from: the shape and slot, the slot's description, every binary slot of the
unit, and the target. When `.forma/prose/<unit>/<slot>.md` starts with
`<!-- forma:prose inputs=<that hash> -->`, its text fills the slot.
Otherwise the slot says the prose is pending, and
`.forma/prompts/<unit>.md` gives the spec writer the unit's binary parts,
the target, what to write and the exact file and first line to write.

`forma.lock` records the shape, its version and the digest of its folder,
the partition's inputs, each unit's inputs, each prose slot's inputs and
whether it was cached or pending, and the hash of every file written. A
projection whose inputs have not changed writes the same bytes, and a file
an earlier projection wrote that this one does not is removed.

## Reading code

`check`, `diagram --code`, `extract` and `score` read a source tree with
one reader per language. A C or C++ file's quoted `#include`s are resolved
beside the file, then from the tree's root; angle-bracket includes are the
system's. A C++ named module (`.cppm`, `.ixx`, `.mpp`, or any C++ file
that declares one) is found by its `export module` line: `import name;`
resolves to the file that declares the interface, `import :part;` to a
partition of the importing file's own module, an implementation unit's
`module name;` to its interface, and `import "header";` like a quoted
include. Modules outside the tree, `std` among them, are not followed. A TypeScript or JavaScript file's relative imports are resolved
with the usual extensions and `index` files; package imports are outside
the tree. A Go file's imports under the module in `go.mod` are folders of
the tree; a `_test.go` file's imports are not read. Files under hidden
folders, `node_modules`, `vendor`, `build` and `dist` are skipped.

A target's `path=` names a folder when it ends in `/` or has no extension,
and otherwise one file, so a domain of a flat tree can be one module file.

The public surface of a domain, which the frozen check compares, is its
header files with comments and spacing dropped for C, the `export`
declarations of its module interfaces for C++, its lines that start
with `export` for TypeScript, and its exported declarations for Go. A
change to a comment, to spacing or to a body leaves it unchanged.

A rule's id is found in a test by its own spelling, `place-mark.2`, or with
every other character turned into an underscore and taken as whole words of
a name, `test_place_mark_2_rejects`; `place-mark.21` does not count for
`place-mark.2`. A file is a test by its name: `_test.go`, `.test.` and
`.spec.`, `test_` and `_test`, or a `test/` or `tests/` folder. `score`
reads test results as JUnit XML, which most test runners can write, and
counts a must rule (every rule but an `accept` marked `should` and quality
requirements) as passing when a passing test case names it and none
failing does.

### Not yet built

- **Known debt.** The design records violations found in existing code as
  a list that may shrink and never grow; where that list lives and how
  `check` reads it is not settled, so `check` reports every violation.
- **Change records.** `diff` compares two folders or a git revision;
  there are no change records yet, so `graph` writes only the current
  state, `validate` does not compare a version bump with `diff`'s
  classification, and `status` does not report a newer major version of a
  required system.
- **Where the frozen surfaces live.** The design keeps them in the lock
  file; `forma.lock` belongs to one projection in one shape, so `check`
  keeps them per target in `partition/<target>.frozen.kdl`.
- **Contract checks across units.** The design projects a crossing's
  interface as a wire contract and checks the contract; `check` reports
  only imports between units, and no contract is projected or checked.
- **Terms in a target of several units.** Only `layout` has a `terms`
  path, so a target of several units has nowhere to place the shared terms.
- **A required system's frozen interface.** The design asks that a
  required system's interface be frozen before a target that requires it
  is partitioned; the map has no way to freeze `exports`, so `partition`
  does not check it.
- **The build loop's report.** `score` takes tokens and seconds on the
  command line, since no format for the build loop's report is fixed.

## Skills and agents

The plugin carries six skills for intent maps beside the six shapes, and
four agents the skills hand narrow jobs to. All follow
[plugins/forma/references/intent-maps.md](../../plugins/forma/references/intent-maps.md):
the `forma` program must be on `PATH`, every skill runs `forma validate`
before it shows anything as done, and nothing is saved or committed
without the person's approval.

| Skill | The person gives | It produces |
| --- | --- | --- |
| `sort` | A brain dump about a whole project | A filing of every statement (intent, target, policy, atlas, question) and a draft atlas; then each system to `ingest` and `target` |
| `draft-map` | Answers to questions about one system, asked one area at a time | A draft intent map, written and validated area by area, with every deferred question listed |
| `ingest` | Prose about one system | A draft intent map marked `draft`, with every assumption listed as a question |
| `target` | The platform for one system | A draft target profile, with the systems it requires flagged |
| `steer` | A new feature, a note, or a fix made to a generated file | The change routed to the layer that owns it, drafted as a diff, with an impact report from `forma diff` and `forma status`, applied only on approval |
| `shape` | An example or a description of a spec format | A shape folder: a manifest with the five required slots, templates and `prose.md` |

| Agent | Job | Writes |
| --- | --- | --- |
| `sorter` | Files each statement of a brain dump and proposes the parts | `sorting.md`, a draft |
| `case-writer` | Writes the cases for one unit from its prompt bundle | `partition/<target>.cases/<unit>.kdl` |
| `spec-writer` | Writes the prose slots of one unit from its prompt bundle | `.forma/prose/<unit>/<slot>.md` |
| `leak-critic` | Finds platform detail in a map | Nothing; it reports |

Claude Code dispatches the agents from `plugins/forma/agents/`. Codex has
no plugin agents, so there a skill reads the agent's file and does its job
as a separate step.

The design names this skill Interview; a shape already has that name, so
the owner named it `draft-map` (2026-12-13).

## Viewer

[viewer/](../../viewer/README.md) is a separate TypeScript page on React
Flow and ELK that reads only the JSON `forma graph` writes: the domain
graph by level, the feature graph, and each target's units with their
status. `make viewer DIR=<folder>` writes the graph and serves it on
127.0.0.1; `make viewer-test` needs Node and is not part of `make test`.

## Fixtures

- [examples/intent-maps/](../../examples/intent-maps/README.md) holds the
  test ladder: tic-tac-toe, the design's worked example unchanged, then
  Boggle, Minesweeper and chess. `TestLadder` validates each rung,
  partitions it, checks that every unit's needs come before it and that
  every operation a feature calls has a unit that implements it, and
  projects it in both shipped shapes.
- `internal/validate/testdata/violations/` plants one of each violation
  that acceptance check C2 names, each on a line marked `VIOLATION <code>`;
  the test requires exactly those problems at exactly those lines.
- `internal/boundary/testdata/ttt-c/` is a small C tree laid out as the
  `terminal-c` target says, with one include across an undeclared
  boundary marked `VIOLATION undeclared-import`; the check must report
  exactly that.
