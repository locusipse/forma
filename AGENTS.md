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
| The viewer: a TypeScript page that draws the architecture graph from `forma serve` (`make serve DIR=<folder>`) and the intent map from `forma graph` JSON | [viewer/README.md](viewer/README.md); verify with `make viewer-test` (needs Node) |
| The intent-map skills and agents | [Intent map rules](plugins/forma/references/intent-maps.md), `plugins/forma/skills/{sort,draft-map,ingest,target,steer,shape}/`, `plugins/forma/agents/` |
| The `forma` program: intent maps, its commands and their tests | [Intent maps](docs/guides/intent-maps.md), `cmd/forma/`, `internal/`, [examples/intent-maps/](examples/intent-maps/), [shapes/](shapes/) (shapes that are only projected) |
| The architecture graph in `graph/`: `forma lint`, `forma fmt` on a graph, `forma id`, the derived SQLite view with `forma view`, `forma query` and `forma note`, the server of the viewer with `forma serve` (the routes and formats are in the guide's "Serving the viewer"), the structure check of `forma check` with `graph/placement.kdl`, the eval data file and results file with `forma evals` and `forma results`, and the level four specs and the build plan with `forma spec` and `forma plan`, and the projections `forma render product` and `forma diagram <node>` | [Graph guide](docs/guides/graph.md), `internal/arch/`, `internal/store/` (the only package that imports the SQLite driver), `internal/archview/` (the projections), `internal/cli/render.go`, `internal/cli/arch.go`, `internal/cli/view.go`, `internal/cli/serve.go` (`go test ./internal/cli -run TestServeGraphFixture -update` rewrites `viewer/testdata/lending-desk.graph-view.json`, and `-run TestServeQueryFixture -update` the page's `lending-desk.queries.json`), `internal/cli/structure.go`, `internal/cli/evals.go`, `internal/units/` (the units, the spec of each and the plan; `go test ./internal/units -update` rewrites the kept specs under its `testdata/`), `internal/cli/spec.go`, [examples/graph/](examples/graph/) (`lending-desk` for the commands' tests, and `game-engine`, a graph with no code for the grain experiment, with `TestGameEngineExample`) |
| Requirements and incoming work | [PRD](https://github.com/locusipse/products/blob/main/forma/prd.md), [inbox](https://github.com/locusipse/products/tree/main/forma/inbox) |
| Writing and plugin packaging | [Project standards](https://github.com/locusipse/project-standards) |
| Branches, commits and pull requests | [Git rules](https://github.com/locusipse/project-standards/blob/main/general/git.md) |

Keep each shape’s method and templates together under its skill directory;
a shipped shape's projection files go in its `projection/` folder there.
The `forma` program is Go with no cgo; its modules, kdl-go and the SQLite
driver `github.com/ncruces/go-sqlite3` (SQLite translated to Go; only
`internal/store` imports it), are pinned in `go.mod` and vendored, so `make
test` runs offline. To move a pin, run `go get <module>@<tag>`, `go mod tidy`
and `go mod vendor`; both modules are public, so no `GOPRIVATE` is needed. The
binary is about 20 MB.
Before reporting done, run `make test` (the package checks, then `gofmt`,
`go vet` and `go test`) and `git diff --check`. For packaging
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
