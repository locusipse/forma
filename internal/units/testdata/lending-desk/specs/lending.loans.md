# lending.loans

The level four spec of one unit, generated from the graph. Change the graph, not this file.

## Node

- Name: `lending.loans`
- ID: `SVC-01a27f54-f150-72c7-b4e4-686007be85e8`
- Short ID: `SVC-07be85e8`
- Kind: service
- System: `lending`
- Class: budget

## Intent

Records a loan and its due date.

## Pattern

`service`, version `1`. Patterns are kept in another repository and this program does not read them yet.

## Invariants

- A copy is on loan to at most one member.

## Exposes

### `lend`, `return-copy`

- Promise: A loan is recorded before the call returns.

## Evals

- `SVC-01a27f54-f150-72c7-b4e4-686007be85e8:invariant:1` invariant: A copy is on loan to at most one member.
- `SVC-01a27f54-f150-72c7-b4e4-686007be85e8:promise:1` promise (exposes lend, return-copy): A loan is recorded before the call returns.
- `SVC-01a27f54-f150-72c7-b4e4-686007be85e8:contract:LIB-01a27f54-e1bd-7800-a951-b0111119df74` contract (exposes find-book): lending.loans uses find-book of catalog.search
- `FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14:accept:1` accept (feature `lending.borrow-a-book`): A member who borrows a held book sees its due date.
  - Given: a book with one free copy
  - When: a member borrows it
  - Then: the loan has a due date

## Features landing here

- `lending.borrow-a-book` (`FEAT-4b9d1a14`): A member borrows a book.
  - Uses: `lend`
- `lending.loan-audit-trail` (`FEAT-4a201200`): Staff can see every change to a loan.
  - Uses: `return-copy`

## Decisions

None. No accepted decision is about this unit, the nodes it is nested in, its system or the product.

## Not decided

Open questions and open proposals about this unit, the nodes it is nested in, its system and the product. None of them binds: build nothing on them.

### Proposal `add-reservations` (`PROP-fe751a79`)

- About: `lending`

> Let a member reserve a copy that is on loan.

### Question `reminder-timing` (`Q-a936d25b`)

- About: `lending`
- Undo: cheap
- Option: Send one reminder two days before the due date.
- Option: Send one reminder on the due date.
- Recommended: Send one reminder two days before the due date.

> When should the library remind a member that a book is due?

## Requires

Only what each node exposes is given; nothing else about it belongs in this spec.

### `catalog.search` (`LIB-1119df74`)

Uses: `find-book`

#### `find-book`

- Promise: Every word of a title finds the book.
- Budget: Search 10,000 books, under 20ms
- Takes: text
- Gives: list-of Book
