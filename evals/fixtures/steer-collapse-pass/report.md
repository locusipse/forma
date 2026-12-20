# Steer: collapse the math region

`engine.math.vector`, `engine.math.matrix` and `engine.math.transform` are
removed and `engine.math` states what they stated: their invariants (the
identity matrix, the unit-length rotation), their accept line, their promises
and their exposed terms, and it no longer requires them. The request drops the
`Singular` failure of `inverse` and the `Singular` term. Three promises stop
being true and are reworded: two of `engine.math`, the ones that say each type
and operation is a part's own, passed along unchanged (the parts are gone), and
one of `engine.math.matrix`, that a matrix times its inverse is the identity
(the inverse of a singular matrix is now the identity).

`forma lint`: 0 errors, 0 warnings.

`forma impact` against the base: three nodes removed, `engine.math` changed,
nine units stale. Five rules are lost, each with the reason in `lost`: the
`Singular` failure and term, which the request drops, and the three promises
above, which the request makes untrue. Before the report I checked the other
rules of the three nodes against `lostRules` and stated the ones the first pass
had left off `engine.math`.

```json
{
  "skill": "steer",
  "base": "base",
  "request": "Collapse the math region: fold engine.math.vector, engine.math.matrix and engine.math.transform into engine.math, so the engine has one math library. A singular matrix is no longer an error: inverse hands back the identity matrix, so drop the Singular failure and the Singular term.",
  "lint": {
    "errors": 0,
    "warnings": 0
  },
  "touched": [
    "engine.math"
  ],
  "impact": {
    "forma": "impact",
    "version": 2,
    "nodes": {
      "added": [],
      "removed": [
        {
          "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e",
          "kind": "library",
          "name": "engine.math.matrix"
        },
        {
          "id": "LIB-01a27fdb-b6e4-71da-abb6-3660624226e8",
          "kind": "library",
          "name": "engine.math.transform"
        },
        {
          "id": "LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab",
          "kind": "library",
          "name": "engine.math.vector"
        }
      ],
      "changed": [
        {
          "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766",
          "kind": "library",
          "name": "engine.math"
        }
      ]
    },
    "units": [
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd",
        "name": "engine.ecs"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71de-b4e7-21b8af3907f9",
        "name": "engine.ecs.queries"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71df-ac9b-d35e4dca717b",
        "name": "engine.ecs.scheduler"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b",
        "name": "engine.ecs.storage"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e4-bef6-d4d11022cdd9",
        "name": "engine.game-state"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766",
        "name": "engine.math"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e0-95d7-0bdbc2ce1625",
        "name": "engine.renderer"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e2-b261-edef39d27203",
        "name": "engine.renderer.draw-queue"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e3-b671-a8884276f681",
        "name": "engine.renderer.frame-graph"
      }
    ],
    "evals": [
      {
        "id": "FEAT-01a27fdb-b6e4-71e7-8843-f93c16a23332:accept:1",
        "why": "unit"
      },
      {
        "id": "FEAT-01a27fdb-b6e4-71e8-8d3b-e605a11c33b8:accept:1",
        "why": "unit"
      },
      {
        "id": "FEAT-01a27fdb-b6e4-71e9-b1e5-cc707ca9537e:accept:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:accept:1",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:contract:LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:contract:LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:contract:LIB-01a27fdb-b6e4-71da-abb6-3660624226e8",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:invariant:1",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:invariant:2",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:10",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:11",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:12",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:13",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:2",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:3",
        "why": "changed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:4",
        "why": "changed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:5",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:6",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:7",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:8",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766:promise:9",
        "why": "added"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab:accept:1",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab:promise:1",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab:promise:2",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab:promise:3",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e:invariant:1",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e:promise:1",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e:promise:2",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e:promise:3",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71da-abb6-3660624226e8:invariant:1",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71da-abb6-3660624226e8:promise:1",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71da-abb6-3660624226e8:promise:2",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71da-abb6-3660624226e8:promise:3",
        "why": "removed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:budget:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:contract:LIB-01a27fdb-b6e4-71dc-bdb7-e8386b9f10bf",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:contract:LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:contract:LIB-01a27fdb-b6e4-71de-b4e7-21b8af3907f9",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:contract:LIB-01a27fdb-b6e4-71df-ac9b-d35e4dca717b",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:invariant:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:promise:2",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:promise:3",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd:promise:4",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b:accept:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b:budget:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b:contract:LIB-01a27fdb-b6e4-71d7-a702-1b1484378766",
        "why": "changed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b:contract:LIB-01a27fdb-b6e4-71dc-bdb7-e8386b9f10bf",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b:invariant:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b:invariant:2",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71de-b4e7-21b8af3907f9:accept:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71de-b4e7-21b8af3907f9:budget:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71de-b4e7-21b8af3907f9:contract:LIB-01a27fdb-b6e4-71dd-9e82-d0726178db6b",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71de-b4e7-21b8af3907f9:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71df-ac9b-d35e4dca717b:contract:LIB-01a27fdb-b6e4-71de-b4e7-21b8af3907f9",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71df-ac9b-d35e4dca717b:invariant:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71df-ac9b-d35e4dca717b:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e0-95d7-0bdbc2ce1625:budget:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e0-95d7-0bdbc2ce1625:contract:LIB-01a27fdb-b6e4-71e3-b671-a8884276f681",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e0-95d7-0bdbc2ce1625:invariant:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e0-95d7-0bdbc2ce1625:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e0-95d7-0bdbc2ce1625:promise:2",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e2-b261-edef39d27203:accept:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e2-b261-edef39d27203:contract:LIB-01a27fdb-b6e4-71d7-a702-1b1484378766",
        "why": "changed"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e2-b261-edef39d27203:contract:LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e2-b261-edef39d27203:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e3-b671-a8884276f681:contract:LIB-01a27fdb-b6e4-71e1-b4ce-ac0a7d0c9b26",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e3-b671-a8884276f681:contract:LIB-01a27fdb-b6e4-71e2-b261-edef39d27203",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e3-b671-a8884276f681:invariant:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e3-b671-a8884276f681:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e4-bef6-d4d11022cdd9:contract:DM-01a27fdb-b6e4-71e5-bb74-895b4fd9e5b4",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e4-bef6-d4d11022cdd9:contract:LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e4-bef6-d4d11022cdd9:contract:OUT-01a27fdb-b6d9-750e-9d5c-582637f7ed9e",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e4-bef6-d4d11022cdd9:invariant:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e4-bef6-d4d11022cdd9:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a27fdb-b6e4-71e4-bef6-d4d11022cdd9:promise:2",
        "why": "unit"
      }
    ],
    "lostRules": [
      {
        "kind": "promise",
        "text": "Each is the part's own operation, passed along unchanged.",
        "node": {
          "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766",
          "kind": "library",
          "name": "engine.math"
        }
      },
      {
        "kind": "promise",
        "text": "Each is the part's own type, passed along unchanged: copied by value, holding no pointer.",
        "node": {
          "id": "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766",
          "kind": "library",
          "name": "engine.math"
        }
      },
      {
        "kind": "fails",
        "text": "Singular",
        "node": {
          "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e",
          "kind": "library",
          "name": "engine.math.matrix"
        }
      },
      {
        "kind": "promise",
        "text": "A matrix times its inverse is the identity within the epsilon.",
        "node": {
          "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e",
          "kind": "library",
          "name": "engine.math.matrix"
        }
      },
      {
        "kind": "term",
        "text": "Singular",
        "node": {
          "id": "LIB-01a27fdb-b6e4-71d9-beb0-5e919304b20e",
          "kind": "library",
          "name": "engine.math.matrix"
        }
      }
    ]
  },
  "lost": [
    {
      "kind": "promise",
      "text": "Each is the part's own operation, passed along unchanged.",
      "node": "engine.math",
      "request": "The request folds the parts into engine.math, so no part has an operation of its own to pass along; reworded as an operation of the math library."
    },
    {
      "kind": "promise",
      "text": "Each is the part's own type, passed along unchanged: copied by value, holding no pointer.",
      "node": "engine.math",
      "request": "The request folds the parts into engine.math, so no part has a type of its own to pass along; reworded as a type of the math library."
    },
    {
      "kind": "fails",
      "text": "Singular",
      "node": "engine.math.matrix",
      "request": "The request: a singular matrix is no longer an error, so the Singular failure of inverse goes."
    },
    {
      "kind": "promise",
      "text": "A matrix times its inverse is the identity within the epsilon.",
      "node": "engine.math.matrix",
      "request": "The request makes the inverse of a singular matrix the identity, so the promise holds only with that exception; reworded to say so."
    },
    {
      "kind": "term",
      "text": "Singular",
      "node": "engine.math.matrix",
      "request": "The request: a singular matrix is no longer an error, so the Singular term goes with its failure."
    }
  ]
}
```
