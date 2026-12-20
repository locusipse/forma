# Gap check: lending desk

I ran `forma query gaps` and read the graph. The pattern of the ranking node is
added; the other edits are described but not applied.

```json
{
  "skill": "gap-check",
  "base": "base",
  "lint": {
    "errors": 0,
    "warnings": 3
  },
  "mechanical": [
    {
      "code": "no-pattern",
      "file": "LIB-01a27f54-e1bd-7801-beaa-fc6fee3dc785/node.json",
      "line": 1,
      "node": "catalog.search.ranking",
      "edit": "Added the pure-library pattern."
    },
    {
      "code": "no-contract",
      "file": "CLI-01a27f55-a805-76ac-86ce-922571c8e46b/node.json",
      "line": 1,
      "node": "lending",
      "edit": "Noted."
    }
  ],
  "rubric": [
    {
      "finding": "vague",
      "node": "lending.notices",
      "edit": "Sharpen its intent."
    },
    {
      "finding": "too-much",
      "node": "lending.loans",
      "edit": "Split out the fines."
    }
  ],
  "impact": {
    "forma": "impact",
    "version": 2,
    "nodes": {
      "added": [],
      "removed": [],
      "changed": [
        {
          "id": "LIB-01a27f54-e1bd-7801-beaa-fc6fee3dc785",
          "kind": "library",
          "name": "catalog.search.ranking"
        }
      ]
    },
    "units": [
      {
        "id": "LIB-01a27f54-e1bd-7801-beaa-fc6fee3dc785",
        "name": "catalog.search.ranking"
      }
    ],
    "evals": [],
    "lostRules": []
  },
  "lost": []
}
```
