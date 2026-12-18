# catalog.model

The level four spec of one unit, generated from the graph. Change the graph, not this file.

## Node

- Name: `catalog.model`
- ID: `DM-01a27f54-e1bd-77ff-b96b-121e7753ee20`
- Short ID: `DM-7753ee20`
- Kind: data-model
- System: `catalog`

## Intent

The books and the copies of each.

## Pattern

`relational-model`, version `1`. Patterns are kept in another repository and this program does not read them yet.

## Invariants

- A copy belongs to exactly one book.

## Exposes

### `Book`, `Copy`

Nothing is said of it.

## Entities

- `Book`
  - Field `title`: text
  - Field `isbn`: text, unique
- `Copy`
  - Field `shelf`: text
  - Belongs to `Book`

## Evals

- `DM-01a27f54-e1bd-77ff-b96b-121e7753ee20:invariant:1` invariant: A copy belongs to exactly one book.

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
