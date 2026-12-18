# Forma

Forma ships Markdown authoring skills for Claude Code and Codex. The output
of a shape is a finished spec. Keep the plugin independent of execution and
ledger services.

## Context routing

| Work | Read first |
|---|---|
| Installation and choosing a shape | [README](README.md) |
| First spec and worked example | [Quickstart](docs/quickstart.md), [version guide](docs/guides/versions.md), [shopping list](examples/shopping-list/README.md) |
| Artifact contracts and versioning | [Spec](https://github.com/locusipse/products/blob/main/forma/specs/spec.md) |
| Package layout and host verification | [Architecture](https://github.com/locusipse/products/blob/main/forma/architecture/architecture.md) |
| Build choices | [ADRs](https://github.com/locusipse/products/blob/main/forma/adrs/README.md) |
| How the product is tested and verified | [forma/verification](https://github.com/locusipse/products/tree/main/forma/verification) |
| Shared checks and amendments | [Authoring](plugins/forma/references/authoring.md) |
| The viewer: a TypeScript page that draws the architecture graph from `forma serve` (`make serve DIR=<folder>`) | [viewer/README.md](viewer/README.md); verify with `make viewer-test` (needs Node) |
| The architecture graph in `graph/`: `forma lint` (of a graph of node folders, and of a pattern folder given as a path, with [examples/patterns/](examples/patterns/)), `forma fmt` on a graph, `forma id`, the derived SQLite view with `forma view`, `forma query` (the shape rows are `internal/store/shape.go`, its hub threshold documented in the guide) and `forma note`, the server of the viewer with `forma serve` (the routes and formats are in the guide's "Serving the viewer"), the structure check of `forma check` with `graph/placement.json`, the eval data file and results file with `forma evals` and `forma results`, the level four specs and the build plan with `forma spec` and `forma plan`, the projections `forma render product` and `forma diagram <node>`, and the changes to a graph: `forma impact <base>` (what a change to the graph touches, in `internal/impact/`, `internal/cli/impact.go`) and `forma record <ref> <status>` (moves a record's status, `internal/cli/record.go`) | [Graph guide](docs/guides/graph.md), `internal/arch/` (`manifest.go` reads node and pattern folders against `schema/`, the published JSON Schemas, and the file rules; `graph.go` links the node folders into one graph, ordered by when each node was minted (parents, full names, the product node, references); `semantics.go` holds the checks across nodes; `records.go` holds the record and parking rules and which decisions bind a node; `stale.go` hashes a folder; `record.go` rewrites a record's status for `forma record`; `format.go` mints IDs and names folders for `forma fmt`; `placement.go` and `structure.go` read `placement.json` and check imports; `jsonschema.go` is the subset validator), `schema/`, `internal/store/` (the only package that imports the SQLite driver), `internal/archview/` (the projections), `internal/store/derive.go` (the view's rows from the graph), `internal/units/` and `internal/impact/` (units, specs, plan and staleness), `internal/cli/record.go`, `internal/cli/render.go`, `internal/cli/arch.go`, `internal/cli/view.go`, `internal/cli/serve.go` (`go test ./internal/cli -run TestServeGraphFixture -update` rewrites `viewer/testdata/lending-desk.graph-view.json`, and `-run TestServeQueryFixture -update` the page's `lending-desk.queries.json`), `internal/cli/structure.go`, `internal/cli/evals.go`, `internal/cli/spec.go` (`go test ./internal/units -update` rewrites the kept specs under `internal/units/testdata/`), [examples/graph/](examples/graph/) (`lending-desk` for the commands' tests, and `game-engine`, a graph with no code for the grain experiment, with `TestGameEngineExample`) |
| The graph skills `author`, `gap-check`, `steer`, `architect` and `capture` in the plugin edit `graph/` in place and report `forma impact`; `shape-check` edits nothing and returns a report (`plugins/forma/skills/`, with the shared `plugins/forma/references/graph-loop.md` and `graph-format.md`), and the evals of them and of the six shapes: the evals in `evals/` grade a saved trial folder with no model (the graph skills with the `forma` program, the shapes by reading the documents against their templates in `evals/shapes.py`), run in `make test`, and the live runner (`python3 -m evals live`, which calls models) needs the owner's go-ahead and runs observed | [evals/README.md](evals/README.md); a change to a skill's report keys, or to a line `GRADER_LINES` in `evals/test_skills.py` lists, changes its grader and `evals/test_skills.py` together (the hub threshold in the `shape-check` skill is `HubThreshold` in `internal/store/shape.go`), and a change to a shape's templates or ID rules changes `evals/shapes.py` and its fixtures; a new skill changes `tests/hosts.sh` and `tests/test_package.py` |
| Requirements and incoming work | [PRD](https://github.com/locusipse/products/blob/main/forma/prd.md), [inbox](https://github.com/locusipse/products/tree/main/forma/inbox) |
| Writing and plugin packaging | [Project standards](https://github.com/locusipse/project-standards) |
| Branches, commits and pull requests | [Git rules](https://github.com/locusipse/project-standards/blob/main/general/git.md) |

Keep each shape’s method and templates together under its skill directory.
The `forma` program is Go with no cgo; its one module, the SQLite
driver `github.com/ncruces/go-sqlite3` (SQLite translated to Go; only
`internal/store` imports it), is pinned in `go.mod` and vendored, so `make
test` runs offline. The program reads no KDL: `tools/convert/` is a Go module of
its own, with its own vendored kdl-go, that converts a graph written in KDL
once (it keeps the comment that opens `atlas.kdl` as the product's background), and `make convert-test` runs its test (`make test` includes it); it is
temporary, and its README lists what goes when it is removed. To move a pin, run `go get <module>@<tag>`, `go mod tidy`
and `go mod vendor`; the module is public, so no `GOPRIVATE` is needed. The
binary is about 20 MB.
Before reporting done, run `make test` (`gofmt`, `go vet` and `go test`, then
the converter's test, the package checks, then the model-free layer of the skill evals) and
`git diff --check`. For packaging
changes also run the two-host smoke test described in the architecture.

## Workflow

Every change starts with a proposal in products: a pull request that adds
a file under its `proposals/`. That pull request's number is the change ID
`P-<number>`. Every branch and pull request of the change carries it: the branch
description starts `p-<number>-` and the PR title starts `P-<number> `
([changes](https://github.com/locusipse/workspace/blob/main/docs/changes.md)).

Forma's [spec](https://github.com/locusipse/products/blob/main/forma/specs/spec.md), [architecture](https://github.com/locusipse/products/blob/main/forma/architecture/architecture.md)
and [ADRs](https://github.com/locusipse/products/blob/main/forma/adrs/README.md) moved to products in change P-53
(2026-12-10); this repository keeps none of its own. A change to how
Forma behaves or is built updates them there, as its own pull request with
the same change ID; a lasting decision gets an ADR there.
