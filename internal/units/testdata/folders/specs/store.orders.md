# store.orders

The level four spec of one unit, generated from the graph. Change the graph, not this file.

## Node

- Name: `store.orders`
- ID: `SVC-01a27f60-0000-7000-8000-000000000003`
- Short ID: `SVC-00000003`
- Kind: service
- System: `store`

## Intent

Takes and keeps orders.

## Pattern

None.

## Evals

- `SVC-01a27f60-0000-7000-8000-000000000003:contract:LIB-01a27f60-0000-7000-8000-000000000004` contract (exposes lookup): store.orders uses lookup of store.catalog
- `FEAT-01a27f60-0000-7000-8000-000000000007:accept:1` accept (feature `store.checkout`): pay
  - Given: a basket
  - When: the customer pays
  - Then: an order exists

## Features landing here

- `store.checkout` (`FEAT-00000007`): A customer pays for a basket.

## Decisions

Accepted decisions about this unit, the nodes it is nested in, its system and the product. They bind how it is generated.

### Decision `store.orders-in-sqlite` (`ADR-00000008`)

- About: `store.orders`

> Orders live in one SQLite file.
>
> It keeps the shop to one process.

### Decision `store.money-in-cents` (`ADR-0000000a`)

- About: `store`

> Money is an integer count of cents.

## Not decided

Open questions and open proposals about this unit, the nodes it is nested in, its system and the product. None of them binds: build nothing on them.

### Proposal `store.add-refunds` (`PROP-0000000d`)

- About: `store.orders`

> Let a customer return an order.

## Requires

Only what each node exposes is given; nothing else about it belongs in this spec.

### `store.catalog` (`LIB-00000004`)

Uses: `lookup`

#### `lookup`

- Promise: A lookup returns the item or nothing.
