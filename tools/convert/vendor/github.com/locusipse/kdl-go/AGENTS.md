# kdl-go

A Go library that reads and writes KDL, versions 1 and 2, without losing
anything that was in the file: comments, spacing, commented-out elements and
source positions. No dependency beyond the standard library. The repository
is under the MIT licence.

Follow [project-standards](https://github.com/locusipse/project-standards).
For locusipse members, the workspace guide also applies. This guide adds only
what is specific to this repository.

## Context routing table

| If the work is about… | Read first |
|---|---|
| What the library is, its status and a first program | [README.md](README.md) |
| Building, testing, fuzzing, updating the official suites | [CONTRIBUTING.md](CONTRIBUTING.md) |
| What changed in each release | [CHANGELOG.md](CHANGELOG.md) |
| Reporting a vulnerability | [SECURITY.md](SECURITY.md) |
| How contributors are expected to behave | [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) |
| The document model and its accessors | [document.go](document.go), [value.go](value.go) |
| The parser: nodes and entries, strings, character classes | [parse.go](parse.go), [strings.go](strings.go), [chars.go](chars.go) |
| The writer and the canonical form | [write.go](write.go) |
| Whole-document tests through the public API | [integration_tests/](integration_tests/) |
| The official KDL suites, copied from upstream, and their licence | [integration_tests/testdata/kdl-org/](integration_tests/testdata/kdl-org/README.md) |
| Replacing the copied suites from upstream | [scripts/update-tests.sh](scripts/update-tests.sh) |
| Branches, commits and pull requests | [Git rules](https://github.com/locusipse/project-standards/blob/main/general/git.md) |

Register every new top-level directory or document in this table.

## Rules

- **Nothing private goes here.** The repository is to be made public: no
  links to or content from private locusipse repositories, product plans or
  internal names beyond what is already public.
- **Standard library only.** No dependencies. A feature that needs one is
  out of scope.
- **Nothing is lost.** A parsed document written back unchanged is byte for
  byte the file that was read, and an edit rewrites only the element that
  changed. The integration tests check both on every document of the
  official suites; a change that weakens either is a breaking change.
- **The official suites are not edited.** The files under
  `integration_tests/testdata/kdl-org/` change only through
  `scripts/update-tests.sh`, in a change of their own. They are CC BY-SA
  4.0; that licence covers that directory only.
- **The specification decides.** Where the suites and the KDL specification
  disagree, follow the specification and say so in the change.
- **Compatibility is named.** A change to the public API, to what parses, or
  to what `Bytes` and `Format` write says so in the CHANGELOG.
- **No automatic CI.** No workflow with a push, pull request or tag trigger
  may be added. Run the verify commands below locally.
- **Consumers pin a tag.** Releases are tags (`vX.Y.Z`); tagging needs the
  owner's go-ahead.

## Workflow

Follow [git.md](https://github.com/locusipse/project-standards/blob/main/general/git.md):
branch by intent, never commit to `main`, open draft pull requests, and
the owner merges. Sign off every commit (`git commit -s`).

Every change starts with a proposal, whose number is the change ID
`P-<number>`. Every branch and pull request of the change carries it: the
branch description starts `p-<number>-` and the PR title starts
`P-<number> `.

Before reporting work done, run `go vet ./...`, `gofmt -l .` (it must print
nothing) and `go test ./...`.
