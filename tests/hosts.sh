#!/bin/sh
# Install and check the Forma plugin in both hosts inside a disposable container.
# Run make host-test HOST_IMAGE=<local-image> from the repository root.
set -eu
codex plugin marketplace add /src
codex plugin add forma@forma
codex plugin list | grep -E 'forma@forma.*installed, enabled'
claude plugin marketplace add /src
claude plugin install forma@forma
claude plugin list | grep 'forma@forma'
claude plugin validate /src/plugins/forma
for name in baseline lightweight checks-first interview spec-kit regenerative author gap-check steer architect capture shape-check queue; do
    test -f "$HOME/.codex/plugins/cache/forma/forma/0.6.0/skills/$name/SKILL.md"
done
