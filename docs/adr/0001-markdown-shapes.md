# ADR 0001 — Each methodology ships as a Markdown skill

**Status** · Implemented

## Context

The same engineer may need a short acceptance spec for one change and a
full design and test plan for another. Both hosts already discover skills
and read Markdown.

## Decision

Ship a skill directory per shape and keep its templates alongside it. Use
the host’s skill selection for choosing a methodology. Share the rules for
traceability and preserving earlier versions across the shapes.

## Consequences

A new methodology can be added as files. Each shape can change its own
artifact structure. Semantic checks and review rely on the engineer and
host reading the spec. Package tests check discoverability and links.
