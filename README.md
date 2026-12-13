# Forma

![An architect and an assistant compare a drawing with a model of the forum.](images/banner.webp)

Forma is a plugin for Claude Code and Codex that turns an idea into a
reviewed Markdown specification. The engineer chooses a shape for the
feature and invokes its skill. Each shape defines its own artifacts and
acceptance checks. Finished versions stay in the project and can be read by
any engineer or build tool. Forma has no database or service, and it does
not run or track the work a spec describes.

Forma is gaining a second way in, change P-94: an intent map, written in
KDL, states what a system does and where its boundaries lie, and a `forma`
program in Go checks it and generates specs from it. The program never
calls a model. The plugin's `sort`, `draft-map`, `ingest`, `target`, `steer`
and `shape` skills draft and correct maps with the person. See
[Intent maps](docs/guides/intent-maps.md) for what is built so far.

## Status

Status (2026-12-09): version 0.1.0 ships six shapes as Markdown skills, with
amendment and regeneration of finished versions. `make test` checks package
integrity and that each skill's links reach its templates and the authoring
protocol; it does not check the links inside the artifacts a shape writes. In the [recorded host trial](docs/guides/host-authoring.md#recorded-trial),
Codex CLI 0.174.0 loaded the installed plugin and authored a finished
specification; Claude Code 2.1.339 installed the same package but produced
no spec, because its model request hit the weekly usage limit. The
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
| [Intent maps](docs/guides/intent-maps.md) | The `forma` program: checking a map and formatting it |
| [Tic-tac-toe intent map](examples/intent-maps/tic-tac-toe/) | The design's worked example, used as the first fixture |

The [Planar license notice](licenses/planar.txt) accompanies the adapted
Baseline method.
