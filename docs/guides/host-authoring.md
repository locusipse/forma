# Verify authoring through a host

Use this exercise to check that the installed Lightweight skill can turn a
change request into a spec grounded in existing code. It needs a signed-in
host with model capacity. Use a disposable checkout of the
[workspace snapshot](https://github.com/locusipse/workspace/tree/1eb3aec076718b790c0ac3a61e0da5bc4cc54ab9)
for each host so one host cannot read the other's result.

Install Forma using the [checkout instructions](../../README.md#getting-started)
and start a new session in the disposable workspace. Select the Lightweight
skill and give it this brief:

> Inspect `scripts/workspace.sh`, including `entries` and `cmd_status`.
> Specify a change to `workspace.sh status`. When
> `WORKSPACE_CHANGED_ONLY` is exactly `1`, omit clean present repositories
> and keep missing and changed repositories in manifest order, with the
> existing line format. For every other value retain the current output.
> Keep other commands unchanged. Write the finished specification to
> `specs/changed-only/v1/spec.md`. Leave the implementation alone.

## Inspect the result

1. Confirm the host read the installed Lightweight skill, its shared authoring
   rules and the existing shell source. Record the host and plugin versions.
2. Read the finished document. Trace each requested behavior to a stable
   requirement and an observable check. Verify the account of existing
   behavior against the pinned source. The checkout should contain only
   the new specification and any disposable host bookkeeping.
3. Challenge the checks with a manifest ordered `zeta`, `alpha`, `middle`.
   Put one untracked file in `zeta`, leave `alpha` missing and make
   `middle` clean. Capture the existing status output before trying a future
   implementation. The expected filtered output consists of the first two
   complete lines, byte for byte. An implementation that sorts rows, drops
   missing rows, counts only tracked changes, or keeps all three rows fails.
4. Compare each of unset, empty, `0` and `01` against the full captured
   output. Exercise another subcommand with the variable set to confirm its
   behavior is preserved. A spec may use equivalent fixtures.

Record packaging, model execution and the review of the resulting artifact
separately. A host that stops at sign-in or a usage limit has no authoring
result for that run.

## Recorded trial

Codex CLI 0.174.0 loaded Forma 0.1.0 from its installed plugin cache,
read the skill, template, shared rules and shell source, and authored
[a finished v1 specification](../../examples/workspace-status/v1/spec.md).
Its four requirements map to four checks. It verified the existing output
with a mixed fixture that included a clean repository one commit ahead of
its upstream. That repository's porcelain count was zero. A filter based on
upstream divergence would keep the wrong row. Comparing the checkout before
and after the turn found only the new spec.

Claude Code 2.1.346 loaded Forma 0.1.0 from its installed plugin cache,
read the Lightweight skill, the shared authoring rules, its template and the
shell source, and authored a finished v1 specification from the brief. The
spec passed the inspection steps above. Each requirement traces to a check,
and the challenge fixture's expected two lines follow from its rule. Like the
Codex spec, it omits a clean repository that is ahead of its upstream.
Comparing the checkout before and after the turn found only the new spec.
