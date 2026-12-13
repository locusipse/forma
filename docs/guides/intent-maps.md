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

## Fixtures

- [examples/intent-maps/tic-tac-toe/](../../examples/intent-maps/tic-tac-toe/)
  is the design's worked example, unchanged: it validates with nothing to
  report.
- `internal/validate/testdata/violations/` plants one of each violation
  that acceptance check C2 names, each on a line marked `VIOLATION <code>`;
  the test requires exactly those problems at exactly those lines.
