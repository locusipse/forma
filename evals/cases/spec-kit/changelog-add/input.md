Project principles: everything runs offline; files stay plain Markdown that a
person can edit; running the same command twice on the same file gives the
same bytes, so nothing generated contains a time or a random value.

Feature: `changelog add TEXT` appends the line `- TEXT` under the
`## Unreleased` heading of `CHANGELOG.md` in the current folder, after the
entries already there. When the file does not exist it is created with that
heading first. An empty TEXT prints a message to standard error and exits with
status 1 without touching the file. Every other line of the file stays byte for
byte as it was.
