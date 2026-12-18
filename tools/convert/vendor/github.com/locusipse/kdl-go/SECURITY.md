# Security Policy

## Supported versions

kdl-go is pre-1.0. Security fixes are applied to the latest released tag on
the `main` branch.

## Reporting a vulnerability

Please report security-sensitive issues privately rather than opening a public
issue:

- Preferred: open a [GitHub security advisory](https://github.com/locusipse/kdl-go/security/advisories/new)
  for this repository.
- Alternatively, email **manuel.rdrs@gmail.com** with details and, if possible,
  a minimal reproduction.

You can expect an initial acknowledgement within a few days. Once a fix is
available, it will be released and the advisory published with credit unless you
prefer to remain anonymous.

## Scope notes

kdl-go is a parsing and writing library. It reads no files, opens no network
connections and runs nothing. The relevant attack surface is untrusted
input to `Parse` and `ParseVersion`:

- **A panic** on any input. The parser must return an error instead.
- **Unbounded work.** Time or memory out of proportion to the size of the
  input. Deeply nested children blocks use the call stack in proportion to
  their depth; a program that parses untrusted documents should limit their
  size.
- **Wrong output.** A document that `Bytes` or `Format` writes and that does
  not parse back to the same data.
