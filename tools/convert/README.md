# convert

The one-time converter from graphs written in KDL to node folders. It is a Go
module of its own so that the `forma` program does not depend on a KDL reader;
it vendors `kdl-go` in `vendor/` and builds offline. `main.go` documents the
commands.

It is temporary. It stays only while a graph or pattern written in KDL may
still need converting and while its test is the proof that a converted graph
answers the same queries as the KDL did (`testdata/golden`).

Remove it, in one change, when the skill evals and the graph skills no longer
hold or write KDL and no other graph is left to convert:

- the `tools/convert/` folder, with its `testdata/` and `vendor/`;
- the `convert-test` target and its use in `test` in the `Makefile`;
- the sentence about the converter in `AGENTS.md` and the paragraph about it in
  `docs/guides/graph.md`.
