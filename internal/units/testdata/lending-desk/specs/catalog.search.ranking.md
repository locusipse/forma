# catalog.search.ranking

The level four spec of one unit, generated from the graph. Change the graph, not this file.

## Node

- Name: `catalog.search.ranking`
- ID: `LIB-01a27f54-e1bd-7801-beaa-fc6fee3dc785`
- Short ID: `LIB-ee3dc785`
- Kind: library
- System: `catalog`
- Nested in: `catalog.search`

## Intent

Orders the books found, best match first.

## Pattern

`pure-library`, version `1`. Patterns are kept in another repository and this program does not read them yet.

## Invariants

- A title match ranks above a match on another field.

## Exposes

### `rank`

- Takes: list-of Book
- Gives: list-of Book

## Evals

- `LIB-01a27f54-e1bd-7801-beaa-fc6fee3dc785:invariant:1` invariant: A title match ranks above a match on another field.

## Features landing here

None.

## Decisions

Accepted decisions about this unit, the nodes it is nested in, its system and the product. They bind how it is generated.

### Decision `use-sqlite` (`ADR-08653dd5`)

- About: `catalog`

> The catalog is kept in one SQLite file. Plain files could not
> answer a search by title without reading every entry.

## Not decided

None. No open question or open proposal is about this unit, the nodes it is nested in, its system or the product.

## Requires

Nothing.
