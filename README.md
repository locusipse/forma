# Forma

Forma helps an engineer turn an idea into a reviewed Markdown specification.
Choose a shape for the feature and invoke its skill in Claude Code or Codex.
Each shape defines its own artifacts and acceptance checks. Finished versions
stay in the project and can be read by any engineer or build tool.

## Install from a local checkout

Access to the private repository is required. In a checkout of this repository,
run the two commands for your host.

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
operations produce a new version and preserve requirement IDs. See the
[spec](docs/spec.md) and [package architecture](docs/architecture.md).

Try the [quickstart](docs/quickstart.md) and [worked example](examples/shopping-list/README.md).
The [Planar license notice](licenses/planar.txt) accompanies the adapted Baseline method.
