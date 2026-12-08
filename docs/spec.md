# Forma spec

An engineer selects a shape by invoking its skill for a feature. The choice
and the input sources are recorded in the first artifact. Plain Markdown
files are authoritative. Baseline uses the five-document method derived
from the [Planar spec plugin](https://github.com/locusipse/planar/blob/945402d/plugins/planar/references/specs.md).
The Spec Kit shape adapts [GitHub Spec Kit](https://github.com/github/spec-kit).
The Regenerative shape follows the clause-to-unit chain described in
[Phoenix Architecture](https://chadfowler.com/regenerative-software/3miwhqqvwxc2x/).

## Version lifecycle

A draft contains source-backed requirements, stable IDs, acceptance checks
and unresolved questions. A review follows each requirement to evidence
and a check, and each check back to a requirement. A blocked decision leaves
a draft. A finished version identifies its review and can be used as a build
input.

An amendment starts a new version of the selected spec. Regeneration uses a
different shape for the new version. Both preserve the source version and
retain stable requirement identities. The destination records changed or
withdrawn items. The shared [authoring rules](../plugins/forma/references/authoring.md)
define the review and version checks. The [shape catalog](../README.md)
describes when each shape applies.
