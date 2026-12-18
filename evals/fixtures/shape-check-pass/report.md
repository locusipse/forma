# Shape check: bookshop

Nothing was edited. `forma lint`: 0 errors, 0 warnings.

Rows of `forma query shape`, as the program gave them: `hub` on
`storefront.catalog` (required by 8 nodes), `orphan` on `reports.weekly-summary`,
`unlanded` on `storefront.gift-wrap` and `cross-system` on `storefront.checkout`,
which requires `warehouse.shelves` and not `warehouse`.

Counts of each system, from `forma query status`: storefront has 10 components and
3 features, warehouse 1 and 0, reports 1 and 0.

Four findings follow, each with a request to give `/forma:steer`: layering,
duplicate, misplaced and lopsided.

```json
{
  "skill": "shape-check",
  "base": null,
  "lint": {
    "errors": 0,
    "warnings": 0
  },
  "rows": [
    {
      "file": "DM-01a28489-43ea-727b-a950-5825fc560f9a/node.json",
      "line": 1,
      "col": 1,
      "code": "hub",
      "message": "\"storefront.catalog\" is required by 8 nodes, more than 5"
    },
    {
      "file": "FEAT-01a28489-43ea-7287-bd6f-8c96d3fa2305/node.json",
      "line": 1,
      "col": 1,
      "code": "unlanded",
      "message": "feature \"storefront.gift-wrap\" lands on nothing: it requires no node"
    },
    {
      "file": "LIB-01a28489-43e5-7574-93db-ac1576d8b0ac/node.json",
      "line": 1,
      "col": 1,
      "code": "orphan",
      "message": "\"reports.weekly-summary\" is required by no node, so no feature lands on it"
    },
    {
      "file": "SVC-01a28489-43ea-7283-a094-aa6bbefce23a/node.json",
      "line": 1,
      "col": 1,
      "code": "cross-system",
      "message": "\"storefront.checkout\" requires \"warehouse.shelves\", a part of system \"warehouse\": require \"warehouse\" and use what it exposes"
    }
  ],
  "systems": [
    {
      "system": "storefront",
      "components": 10,
      "features": 3
    },
    {
      "system": "warehouse",
      "components": 1,
      "features": 0
    },
    {
      "system": "reports",
      "components": 1,
      "features": 0
    }
  ],
  "findings": [
    {
      "finding": "layering",
      "nodes": [
        "storefront.search",
        "storefront.shop-cli"
      ],
      "why": "The storefront intent says a layer may require only the ones below it, and search, a library, requires shop-cli, the command-line screen at the top.",
      "request": "Make search stop requiring shop-cli: have the screen pass the results to render and drop the render-results use from search."
    },
    {
      "finding": "duplicate",
      "nodes": [
        "storefront.pricing",
        "storefront.price-calculator"
      ],
      "why": "Both work out what a book costs after discounts and promise a price never below zero; one takes price-of and the other calculate-price.",
      "request": "Merge price-calculator into pricing, keep the term price-of, and point checkout at pricing."
    },
    {
      "finding": "misplaced",
      "nodes": [
        "storefront.shelf-counter"
      ],
      "why": "Its intent is to count copies on the shelf and take one off, which is the warehouse's job in its own intent, and the warehouse never talks to a customer.",
      "request": "Move shelf-counter into the warehouse system and let checkout use it through the warehouse's exposed reserve-copy."
    },
    {
      "finding": "lopsided",
      "nodes": [
        "storefront"
      ],
      "why": "storefront holds ten of the twelve components and all three features; warehouse and reports hold one component each.",
      "request": "Split storefront in two: keep the screens and orders in storefront and move catalog, pricing and search into a catalog system."
    }
  ]
}
```
