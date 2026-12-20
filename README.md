# Forma

![An architect and an assistant compare a drawing with a model of the forum.](images/banner.webp)

Forma is a plugin for Claude Code and Codex that turns an idea into a
reviewed Markdown specification. The engineer chooses a shape for the
feature and invokes its skill. Each shape defines its own artifacts and
acceptance checks. Finished versions stay in the project and can be read by
any engineer or build tool. Forma has no database or service, and it does
not run or track the work a spec describes.

Forma has a second way in: an architecture graph, written as one folder
with a JSON manifest for each node in a project's `graph/` folder, states its systems, components and features, and
a `forma` program in Go checks it, draws views of it and generates specs and
a build plan from it. The program never calls a model. Six more skills in
the plugin write, change and review the graph for you. See the
[architecture graph guide](docs/guides/graph.md).

## Status

Status (2026-12-20): version 0.6.0 ships six shapes as Markdown skills, with
amendment and regeneration of finished versions, and six skills for the
architecture graph (below), which edit its node folders (`node.json` manifests
and the files they list). The graph skills and the shapes have model-free evals in
`make test`; the live layer, which calls models, runs only with `--live`
([how](evals/README.md#the-live-layer)). `make test` checks package
integrity and that each shape skill's links reach its templates and the
authoring protocol, and that each graph skill (`author`, `gap-check`, `steer`,
`architect`, `capture`, `shape-check`) links the graph loop and format references; it does not check the links inside the artifacts a shape writes. In the [recorded host trial](docs/guides/host-authoring.md#recorded-trial),
Codex CLI 0.174.0 loaded the installed plugin and authored a finished
specification, and Claude Code 2.1.346 did the same on 2026-12-14. The
repository is private; the documented installation is from a local checkout.

## Getting started

Access to the private repository is required. In a checkout of this
repository, run the two commands for your host.

```sh
# Claude Code
claude plugin marketplace add "$PWD"
claude plugin install forma@forma

# Codex
codex plugin marketplace add "$PWD"
codex plugin add forma@forma
```

Start a new session. In Claude Code, invoke `/forma:lightweight`. In Codex,
select Forma’s `lightweight` skill in the skill picker. For example, ask it
to specify a reading-list export that preserves insertion order and emits a
header for an empty list. Include the existing interface and the output path
if the spec belongs in an established project.

| Shape | Choose it when |
|---|---|
| Baseline | Requirements, design, paths, tests and an ordered task graph need separate review. |
| Lightweight | A small change fits in one document with acceptance checks. |
| Checks-first | The observable behavior can be written as executable examples before the spec. |
| Interview | Decisions still need to be elicited from the engineer. |
| Spec Kit | Project principles should guide specification, planning and tasks. |
| Regenerative | An implementation unit must be reproducible from clauses and canonical requirements. |

### The graph skills

The architecture graph has its own skills. They need the `forma` program on
the PATH (`make build` writes `bin/forma`). Each but one edits the files in
`graph/` in place, gives new nodes their IDs with `forma fmt`, runs `forma lint`,
and reports `forma impact` against a copy of the graph it started from, so you
read the result as an ordinary diff and accept, correct or reject it. The
exception, `shape-check`, edits nothing and returns a report. None commits, and
a record's status moves only with `forma record`.

| Skill | Use it to |
|---|---|
| `author` | Turn a dictated description into a rough graph: the system, its parts, the features with accept lines, and the questions the description leaves open |
| `gap-check` | Find what a graph lacks: the gaps `forma query gaps` lists, and nodes too vague to build from, that hold too much or that need child nodes, each as an edit |
| `steer` | Turn a requested change into edits of the graph's node folders and show what it makes stale and the rules it loses, each with the request that removes it |
| `architect` | Walk the graph with you, one node at a time, from the gaps `forma query gaps` lists: it reads only that node's `forma query` slice, argues a position at a node that holds too much, an edge with no contract or a flagged node, draws on the decisions you accepted, and drafts what you agree. With no one to answer, it records each stop as a question with its options, a recommendation and an `undo` |
| `capture` | Turn a saved run or code worth keeping into a decision, a data model or a signature in the graph, or into a [pattern folder](docs/guides/graph.md#patterns) you name, each with `from` naming the run, or the code symbol and its revision |
| `shape-check` | Review the whole graph without reading code and edit nothing: the rows of `forma query shape` (`orphan`, `unlanded`, `cross-system`, `hub`) as the program gave them, then judged findings (`layering`, `duplicate`, `misplaced`, `lopsided`), each with a request to give `steer` |

In Claude Code they are `/forma:author`, `/forma:gap-check`, `/forma:steer`,
`/forma:architect`, `/forma:capture` and `/forma:shape-check`. In Codex,
select the skill by name. [evals/](evals/README.md) holds their cases and graders.

To amend a finished spec, name its version and the change. To try another
shape, invoke the destination skill and give it the source version. Both
operations produce a new version and preserve requirement IDs.

## Documentation

| Document | What it covers |
|---|---|
| [Spec](https://github.com/locusipse/products/blob/main/forma/specs/spec.md) | Artifact contracts and the version lifecycle |
| [Architecture](https://github.com/locusipse/products/blob/main/forma/architecture/architecture.md) | Package layout and verification |
| [Decisions](https://github.com/locusipse/products/blob/main/forma/adrs/README.md) | Why choices were made |
| [Quickstart](docs/quickstart.md) | A first specification and a second version |
| [Reviewing a changed specification](docs/guides/versions.md) | Comparing amended or regenerated versions |
| [Verify authoring through a host](docs/guides/host-authoring.md) | An installed-host trial on existing code, and its recorded result |
| [Shopping-list example](examples/shopping-list/README.md) | A worked example across versions |
| [The architecture graph](docs/guides/graph.md) | The `forma` program: the graph's files and every command |
| [Lending desk graph](examples/graph/lending-desk/) | The worked example the commands' tests use |
| [Skill evals](evals/README.md) | The cases, graders and live runner of the six graph skills and of the six shapes |

The [Planar license notice](licenses/planar.txt) accompanies the adapted
Baseline method.
