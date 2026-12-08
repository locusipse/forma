# Forma architecture

The repository root is a marketplace. Both host manifests point discovery
at the same installed plugin. Each directory under `plugins/forma/skills/`
contains one skill and its Markdown templates. Relative links resolve inside
the installed plugin. The only shared reference describes source evidence,
IDs, review, amendment and regeneration.

The host reads the chosen skill and writes the feature’s documents in the
engineer’s project. The product needs no executable, database or service.
Tests run outside the plugin package.

## Verification

Run `make test` to check package integrity and artifact links. Run
`make host-test HOST_IMAGE=IMAGE` with a local Docker image containing
Claude Code and Codex to install from a clean, network-isolated container
and inspect the installed package. The container is removed on exit.
Behavioral verification uses a real brief, a reviewed spec, a second version
and a comparison of requirement coverage and source bytes.

For an installed-host trial on existing code, follow the [authoring exercise](guides/host-authoring.md).
