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
a build plan from it. The program never calls a model. Seven more skills in
the plugin write, change and review the graph for you, and a
[queue loop](loops/README.md) for Centurion drives one of them (`forma queue`
needs a release after 0.3.0). See the
[architecture graph guide](docs/guides/graph.md). Forma runs no build: it
[tells a builder](docs/guides/graph.md#building-from-a-design) what to build,
says what is built and loads the results.

A graph can also live outside the code, in a project folder under `~/.forma`.
`forma .` in a repository opens its project on a
[terminal screen](docs/guides/projects.md#the-terminal-screen), or asks to start
one. A node in one project can require what another project exposes, with
`forma link`. See [projects](docs/guides/projects.md).

## Status

Status (2026-12-28): version 0.7.0 ships six shapes as Markdown skills, with
amendment and regeneration of finished versions, and seven skills for the
architecture graph (below), which edit its node folders (`node.json` manifests
and the files they list). The graph skills and the shapes have model-free evals in
`make test`; the live layer, which calls models, runs only with `--live`
([how](evals/README.md#the-live-layer)). `make test` checks package
integrity and that each shape skill's links reach its templates and the
authoring protocol, and that each graph skill (`author`, `gap-check`, `steer`,
`architect`, `capture`, `shape-check`, `queue`) links the graph loop and format references and the questions it may stop on; it does not check the links inside the artifacts a shape writes. In the [recorded host trial](docs/guides/host-authoring.md#recorded-trial),
Codex CLI 0.174.0 loaded the installed plugin and authored a finished
specification, and Claude Code 2.1.346 did the same on 2026-12-14. The
documented installation of the plugin is from a local checkout.

## Getting started

The `forma` program is on the
[release page](https://github.com/locusipse/forma/releases) for macOS on arm64
and Linux on arm64 and x86-64 (`darwin-arm64`, `linux-arm64`, `linux-x86_64`).
On a Mac, run

```sh
curl -fsSLO https://github.com/locusipse/forma/releases/download/v0.3.0/forma-0.3.0-darwin-arm64.tar.gz
mkdir -p "$HOME/forma-0.3.0"
tar -xzf forma-0.3.0-darwin-arm64.tar.gz -C "$HOME/forma-0.3.0"
export PATH="$HOME/forma-0.3.0/bin:$PATH"
forma --help
```

The program holds the viewer: `forma explorer <folder>` opens it for the
project in that folder. The skills alone do not need the program. To install
them, in a checkout of this repository, run the two commands for your host.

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
the PATH (`make build` writes `bin/forma`). Each but two edits the files in
`graph/` in place, gives new nodes their IDs with `forma fmt`, runs `forma lint`,
and reports `forma impact` against a copy of the graph it started from, so you
read the result as an ordinary diff and accept, correct or reject it. The
exceptions are `shape-check`, which edits nothing and returns a report, and
`queue`, which only moves the status of records you decided. None commits, and
a record's status moves only with `forma record`, which itself commits a change
you accept in a [project folder](docs/guides/projects.md#commits-in-a-project-folder).
Each skill lists the questions
it may stop on in a `questions.json` beside it.

| Skill | Use it to |
|---|---|
| `author` | Turn a dictated description into a rough graph: the system, its parts, the features with accept lines, and the questions the description leaves open |
| `gap-check` | Find what a graph lacks: the gaps `forma query gaps` lists, and nodes too vague to build from, that hold too much or that need child nodes, each as an edit |
| `steer` | Turn a requested change into edits of the graph's node folders and show what it makes stale |
| `architect` | Walk the graph with you, one node at a time, from the gaps `forma query gaps` lists: it reads only that node's `forma query` slice, argues a position at a node that holds too much, an edge with no contract or a flagged node, draws on the decisions you accepted, and drafts what you agree. With no one to answer, it records each stop as a question with its options, a recommendation and an `undo` |
| `capture` | Turn a saved run or code worth keeping into a decision, a data model or a signature in the graph, or into a [pattern folder](docs/guides/graph.md#patterns) you name, each with `from` naming the run, or the code symbol and its revision |
| `shape-check` | Review the whole graph without reading code and edit nothing: the rows of `forma query shape` (`orphan`, `unlanded`, `cross-system`, `hub`) as the program gave them, then judged findings (`layering`, `duplicate`, `misplaced`, `lopsided`), each with a request to give `steer` |
| `queue` | Decide the open questions and proposals: a brief and an answer for each, grouped where one principle answers several, each group with a recommendation and what it costs to undo, for you to approve or reject. The [queue loop](loops/README.md) does the same with no one at the prompt until a group is ready |

In Claude Code they are `/forma:author`, `/forma:gap-check`, `/forma:steer`,
`/forma:architect`, `/forma:capture`, `/forma:shape-check` and `/forma:queue`. In Codex,
select the skill by name. [evals/](evals/README.md) holds their cases and graders.

To amend a finished spec, name its version and the change. To try another
shape, invoke the destination skill and give it the source version. Both
operations produce a new version and preserve requirement IDs.

## Documentation

| Document | What it covers |
|---|---|
| [Quickstart](docs/quickstart.md) | A first specification and a second version |
| [Reviewing a changed specification](docs/guides/versions.md) | Comparing amended or regenerated versions |
| [Verify authoring through a host](docs/guides/host-authoring.md) | An installed-host trial on existing code, and its recorded result |
| [Shopping-list example](examples/shopping-list/README.md) | A worked example across versions |
| [The architecture graph](docs/guides/graph.md) | The `forma` program: the graph's files and the graph commands |
| [Settings](docs/guides/settings.md) | `forma config`: what can be set on a machine, and the output programs read |
| [Projects](docs/guides/projects.md) | Graphs kept in Forma's home, the repositories they name, `forma .`, and the use of Planar when it is installed |
| [Lending desk graph](examples/graph/lending-desk/) | The worked example the commands' tests use |
| [Extract](loops/README.md#extract) | `forma extract`: draw a project's graph from its code, in Centurion |
| [Building from a design](docs/guides/graph.md#building-from-a-design) | For someone writing a builder: `forma units`, the commit of a built unit and `forma results` |
| [Loops](loops/README.md) | The Centurion workflows: the queue and intake loops, extract, which draws a graph from code, and repair, catch-up and onboarding over projects |
| [Skill evals](evals/README.md) | The cases, graders and live runner of the graph skills and of the six shapes, and the evals of the queue loop |

The [Planar license notice](licenses/planar.txt) accompanies the adapted
Baseline method.

`make build` and `make build-explorer` write `bin/THIRD-PARTY-NOTICES.txt`, the
licences of the third-party code in the program, with `scripts/notices.sh`. It
goes with the program wherever the program is distributed. A vendored module
without a licence stops it. Code or data that no vendored licence file covers
is in [licenses/third-party/](licenses/third-party).

## License

Forma is under the [MIT license](LICENSE).
