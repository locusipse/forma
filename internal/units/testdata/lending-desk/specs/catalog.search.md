# catalog.search

The level four spec of one unit, generated from the graph. Change the graph, not this file.

## Node

- Name: `catalog.search`
- ID: `LIB-01a27f54-e1bd-7800-a951-b0111119df74`
- Short ID: `LIB-1119df74`
- Kind: library
- System: `catalog`

## Intent

Turns search text into a list of books.

## Pattern

`pure-library`, version `1`. Patterns are kept in another repository and this program does not read them yet.

## Exposes

### `find-book`

- Promise: Every word of a title finds the book.
- Budget: Search 10,000 books, under 20ms
- Takes: text
- Gives: list-of Book

## Evals

- `LIB-01a27f54-e1bd-7800-a951-b0111119df74:promise:1` promise (exposes find-book): Every word of a title finds the book.
- `LIB-01a27f54-e1bd-7800-a951-b0111119df74:budget:1` budget (exposes find-book): Search 10,000 books, under 20ms
- `LIB-01a27f54-e1bd-7800-a951-b0111119df74:contract:DM-01a27f54-e1bd-77ff-b96b-121e7753ee20` contract (exposes Book): catalog.search uses Book of catalog.model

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

Only what each node exposes is given; nothing else about it belongs in this spec.

### `catalog.model` (`DM-7753ee20`)

Uses: `Book`

#### `Book`

Nothing is said of it.
