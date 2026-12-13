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
`--atlas <file>`.

## Commands

| Command | Does |
|---|---|
| `forma validate [dir]` | Parses the atlas, the map and the targets and reports every problem as `file:line:column: severity: message [code]`, then lists every parked feature with its place. `--json` writes the same as JSON; `--watch` checks again on every save. |
| `forma fmt [file-or-dir...]` | Rewrites source files in one layout (one node to a line, four-space indents) that keeps comments and parked nodes, and gives each rule with no id the next free one: `place-mark.4`, `rules.inv2`, `check-word.q1`. `--check` writes nothing and exits 1 if a file would change. |

| `forma partition [dir] [--for <target>]` | Cuts one target into units of work, orders them by their `needs`, and writes `partition/<target>.kdl`. Writes a prompt bundle for each unit that still needs cases, and merges the cases the case writer wrote. `--check` writes nothing and exits 1 if the file is missing or out of date. |
| `forma project [dir] --shape <name> [--for <target>]` | Writes one spec per unit in a spec shape, from a fresh partition: every binary slot filled by the program, every model slot from the prose cache or marked pending, a prompt bundle for the spec writer, and `forma.lock`. Refuses a draft map, a stale partition and a shape whose manifest is not valid. |

Exit codes: 0 success, 1 problems found or a check failed, 2 bad usage or a
file that could not be read or written.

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
| `unknown-operation`, `unknown-interface` | A call to an operation no domain exposes, or a `frozen` interface that does not exist |
| `undeclared-term` | An operation or an export that mentions a term the system does not declare |
| `missing-feature`, `needs-parked`, `needs-cycle` | A `needs` line that points at nothing, at a parked feature, or round a cycle |
| `target-adds-domain`, `unplaced-domain`, `missing-path` | A target that places or uses a domain the map lacks, or leaves one without a path |
| `unknown-resource`, `unused-resource` | A `depends` or `bind` on an undeclared resource, or a resource nothing depends on |
| `quality-incomplete` | A quality requirement without both `measure` and `limit` |
| `rule-at`, `priority`, `entry`, `unknown-level` | A rule placed in a domain the feature does not touch, or a property with a value outside its set |
| `undeclared-requires`, `not-exported` | With an atlas: a `requires` line the atlas does not declare, or a call into another system that it does not export |
| `draft` (warning) | The map still carries its `draft` marker |
| `serial-entry` (warning) | A serial domain that more than one actor enters |

## The partition

A unit is one feature in one domain. A feature that `touches` other
domains gets one more unit per touched domain, named `<feature>/<domain>`.
A domain with an interface and no feature gets an interface unit, named for
the domain, that implements all its operations. Each unit:

- `path`: the one folder it may change, from the target's layout;
- `needs`: the units of the features its feature needs, the interface unit
  of each domain it calls into, and for a touched domain's unit the
  owner's unit;
- `implements` (interface units only, see below) and `calls`;
- `covers`: its feature's rules for its domain, the domain's quality
  requirements, and every policy line that applies to the domain;
- `invariant`: every invariant of its domain;
- `inputs`: the hash of the rules and invariants its cases are written
  from;
- `case` nodes, from the case writer.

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

- **Which feature implements an operation.** The map does not say, so a
  feature's unit has no `implements` line. This is an open question in
  Forma's open questions.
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

## Fixtures

- [examples/intent-maps/tic-tac-toe/](../../examples/intent-maps/tic-tac-toe/)
  is the design's worked example, unchanged: it validates with nothing to
  report.
- `internal/validate/testdata/violations/` plants one of each violation
  that acceptance check C2 names, each on a line marked `VIOLATION <code>`;
  the test requires exactly those problems at exactly those lines.
