# Changelog

All notable changes to kdl-go are recorded here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-12-13

### Added

- `Parse` and `ParseVersion`: a parser for KDL versions 1 and 2. `Parse`
  follows a version marker, and without one tries version 2 and then
  version 1.
- A lossless document model: `Document`, `Node`, `Entry`, `Block` and
  `Value`. It keeps comments, spacing and the way each value was written,
  and keeps every node, entry and children block commented out with a
  slashdash, marked `CommentedOut`.
- `Position` on every node, entry and block, and on every `*Error`.
- `Document.Bytes`: writes an unchanged document byte for byte, and a
  changed one with only the changed elements rewritten.
- `Document.Format`: the canonical form the official test suite defines.
- `Document.Tidy`: one canonical layout that keeps comments, commented-out
  elements, entry order and how each value was written. It is stable, and
  the tidied document parses to the same nodes and values.
- `Document.QuoteStrings`: `Bytes` and `Tidy` write new and changed string
  values in quotes, for files whose authors quote every string.
- Numbers of any size, kept as decimal text, with `Int64`, `BigInt` and
  `Float64`.

[Unreleased]: https://github.com/locusipse/kdl-go/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/locusipse/kdl-go/releases/tag/v0.1.0
