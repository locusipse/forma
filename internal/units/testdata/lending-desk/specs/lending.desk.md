# lending.desk

The level four spec of one unit, generated from the graph. Change the graph, not this file.

## Node

- Name: `lending.desk`
- ID: `CLI-01a27f55-a805-76ac-86ce-922571c8e46b`
- Short ID: `CLI-71c8e46b`
- Kind: command-line
- System: `lending`

## Intent

The command a librarian types to lend and take back a copy.

## Pattern

`command-line`, version `1`. Patterns are kept in another repository and this program does not read them yet.

## Invariants

- A command that fails changes no loan.

## Evals

- `CLI-01a27f55-a805-76ac-86ce-922571c8e46b:invariant:1` invariant: A command that fails changes no loan.
- `CLI-01a27f55-a805-76ac-86ce-922571c8e46b:contract:SVC-01a27f54-f150-72c7-b4e4-686007be85e8` contract (exposes lend, return-copy): lending.desk uses lend, return-copy of lending.loans

## Features landing here

None.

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

### `lending.loans` (`SVC-07be85e8`)

Uses: `lend`, `return-copy`

#### `lend`, `return-copy`

- Promise: A loan is recorded before the call returns.
