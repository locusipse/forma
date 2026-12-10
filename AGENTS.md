# Forma

Forma ships Markdown authoring skills for Claude Code and Codex. The output
of a shape is a finished spec. Keep the plugin independent of execution and
ledger services.

## Context routing

| Work | Read first |
|---|---|
| Installation and choosing a shape | [README](README.md) |
| First spec and worked example | [Quickstart](docs/quickstart.md), [version guide](docs/guides/versions.md), [shopping list](examples/shopping-list/README.md) |
| Artifact contracts and versioning | [Spec](docs/spec.md) |
| Package layout and host verification | [Architecture](docs/architecture.md) |
| Build choices | [ADRs](docs/adr/README.md) |
| How the product is tested and verified | [forma/verification](https://github.com/locusipse/products/tree/main/forma/verification) |
| Shared checks and amendments | [Authoring](plugins/forma/references/authoring.md) |
| Requirements and incoming work | [PRD](https://github.com/locusipse/products/blob/main/forma/prd.md), [inbox](https://github.com/locusipse/products/tree/main/forma/inbox) |
| Writing and plugin packaging | [Project standards](https://github.com/locusipse/project-standards) |
| Branches, commits and pull requests | [Git rules](https://github.com/locusipse/project-standards/blob/main/general/git.md) |

Keep each shape’s method and templates together under its skill directory.
Before reporting done, run `make test` and `git diff --check`. For packaging
changes also run the two-host smoke test described in the architecture.

## Workflow

Every change starts with a proposal in products: a pull request that adds
a file under its `proposals/`. That pull request's number is the change ID
`P-<number>`. Every branch and pull request of the change carries it: the branch
description starts `p-<number>-` and the PR title starts `P-<number> `
([changes](https://github.com/locusipse/project-standards/blob/main/general/changes.md)).
