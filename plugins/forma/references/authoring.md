# Author, check and review a spec

The selected skill names the methodology. Use the engineer’s project directory
and output path. Default to `specs/<feature>/v1/` in that project. Inspect the
existing versions first. Reserve a fresh version directory exclusively when
starting an amendment or a different shape. Continue drafts in place only when
they are clearly marked draft. Keep finished versions intact.

Record the shape, version, source brief and any predecessor in the first
artifact. Use a project-relative path, commit, or named operator statement for
each source. Preserve decisions and distinguish assumptions from open questions.
If an unresolved choice changes an acceptance result, ask for it or return a
draft with that question. Keep credentials and unrelated conversation out.

Give requirements stable IDs starting at PRD-R1 unless the input already has
IDs. Keep IDs across revisions and shapes. Give checks and other referenced
items their own IDs. Define each ID once per version and cite it elsewhere.
Use Markdown headings, list entries or explicit table rows for definitions.
A removed ID has a withdrawn entry pointing to its replacement where relevant.

## Check and review

After drafting, walk from each requirement to its source and at least one
observable acceptance check, then walk back from every check to a requirement.
Resolve every cited ID in that version: in the review, list each cited ID with
the file and line that defines it, and never write that all IDs resolve without
that list. An ID with no line is defined or removed from the citations. Detect duplicates, missing requirements,
unexplained additions, contradictory outcomes and checks that pass even when
the feature is broken. Check the shape-specific conditions in the selected
skill. For existing code, verify cited paths and distinguish observed behavior
from requested changes. Record findings with exact IDs or paths. Fix failures
and repeat the check.

Read the spec from the perspective of a builder who has only these files. For
each acceptance example, try a plausible wrong implementation and explain what
would fail. Pick fixtures that distinguish intended behavior from likely
alternatives. For example, an order-preservation check needs input whose
original order differs from sorted order.
Record the review result, remaining questions and the version reviewed in the
last artifact. Small shapes keep this in their single document. Record an
independent or operator review only if it actually occurred. Mark the version
finished when the checks and review pass and all material decisions have a
source. Report the finished path to the engineer. The spec is the deliverable.

## Amend or regenerate

Read the complete source version. For an amendment, copy its material into a
fresh version and apply the requested changes, naming affected IDs and checks.
For regeneration, select the requested destination skill and write a fresh
version in its form. Keep requirement meanings, IDs, evidence, decisions,
negative cases and open questions. Add a short source-to-target mapping for
IDs that change form or are withdrawn. Map source-only design or task IDs
back to their original version when the destination has no equivalent artifact. Run the destination checks, then compare
both versions requirement by requirement. A change in meaning needs an explicit
decision. Refer to earlier versions by path and version. Record any missing
capability that materially impeded authoring as a numbered gap with evidence.
