# Forma viewer

A local page that shows what `forma graph` writes: the domain graph by
level, the feature graph with parked features greyed, and the partition
units of a target in build order, each with whether its spec is current,
stale or new. Selecting a node shows its rules, invariants, what it needs
and where it is written. The page holds no logic about maps: the program
decides everything it shows.

It is TypeScript on React Flow, laid out with ELK, and reads one JSON
document, the only contract with the program (`"forma": "graph"`,
`"version": 1`). The page is separate from the `forma` binary and needs
Node only to build and serve it.

## Use

From the repository root:

```sh
make viewer DIR=examples/intent-maps/tic-tac-toe
```

writes `viewer/public/graph.json` and serves the page on
`http://127.0.0.1:5173/`. Or build it once, `cd viewer && npm ci && npm run
build`, and open `dist/` from any local file server with a `graph.json`
beside `index.html`; `?src=<path>` loads another file, and any graph file
can be opened or dropped on the page.

How the viewer is installed beside the binary is an open question; this
folder is how it is built and run from a checkout.

## Test

`make viewer-test` type-checks, runs the tests and builds. The tests read
`testdata/tic-tac-toe.json`, which a Go test (`TestViewerFixture` in
`internal/cli`) keeps equal to what `forma graph` writes for the example,
so the page and the program cannot drift apart.
`testdata/lending-desk.graph-view.json` is what `forma serve` answers to
`GET /api/graph` for the lending desk example, kept current by
`TestServeGraphFixture`; the page that queries the server will read it. The
routes are in the [graph guide](../docs/guides/graph.md#serving-the-viewer).

## Not built

The design's later stages: a timeline over change records (there are none
yet), notes on a node that become corrections, and editing a node in the
page.
