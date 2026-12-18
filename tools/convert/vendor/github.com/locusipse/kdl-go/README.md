# kdl-go

A Go library that reads and writes [KDL](https://kdl.dev), versions 1 and 2,
without losing anything that was in the file.

- **Both versions.** `Parse` reads either. A version marker decides; without
  one it tries version 2 and then version 1.
- **Commented-out elements stay.** A node, an argument, a property or a
  children block behind a slashdash (`/-`) is in the document, marked
  `CommentedOut`.
- **Positions.** Every node, entry and children block has its line and
  column, and so does every syntax error.
- **Byte-for-byte round trip.** A parsed document written back unchanged is
  the file that was read. After an edit, only the changed elements are
  rewritten; comments and spacing elsewhere stay as they were.

```go
doc, err := kdl.Parse(src)
if err != nil {
    return err // a *kdl.Error, with a Position
}
for _, n := range kdl.Active(doc.Nodes) {
    fmt.Println(n.Pos, n.Name, n.Args())
}
doc.Nodes[0].SetProp("version", kdl.NewString("1.1.0"))
out := doc.Bytes()
```

`Document.Format` writes the canonical form the official test suite defines:
no comments, sorted properties, decimal numbers. `Document.Tidy` writes one
canonical layout that keeps everything a reader wrote: comments,
commented-out elements, entry order and the way each value was written, with
one node to a line and four-space indents.

No dependencies outside the Go standard library.

## Tests

```sh
go test ./...
```

Tests of single behaviours sit beside the code. Whole-document tests are in
[integration_tests/](integration_tests/) and use only the public API. They
run the official suites and example documents of
[kdl-org/kdl](https://github.com/kdl-org/kdl), for both versions:

- **Conformance.** Each input parses or fails as the suite says, and its
  canonical form matches the expected file.
- **Round trip.** Each document written back unchanged is byte for byte the
  file that was read.
- **Positions.** Each node, entry and block starts where it says it does.
- **Edits.** Changing one entry, or commenting out one node, changes
  nothing else in the file, and undoing it restores the file.
- **Versions.** A document reads the same when the version is detected, and
  a version 1 document survives being written as version 2.
- **Tidy.** Each document's tidy layout parses to the same document, keeps
  every commented-out element, and tidies to itself.

The official files are copied into
[integration_tests/testdata/kdl-org/](integration_tests/testdata/kdl-org/README.md),
unchanged, with the commits they came from. They are licensed CC BY-SA 4.0,
which covers that directory only. To take a newer upstream suite:

```sh
scripts/update-tests.sh   # then run the tests and review the diff
```

`go test -fuzz FuzzParse` fuzzes the parser from those inputs.

## Status

The parser, the document model and the writer are in place for both
versions; the first release is v0.1.0. Not yet: encoding to and from Go
structs.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md), the
[Code of Conduct](CODE_OF_CONDUCT.md) and the
[security policy](SECURITY.md). Changes are listed in the
[CHANGELOG](CHANGELOG.md).

## License

[MIT](LICENSE). The official KDL test suites copied under
`integration_tests/testdata/kdl-org/` are the work of the KDL contributors
and are licensed
[CC BY-SA 4.0](integration_tests/testdata/kdl-org/LICENSE.md).
