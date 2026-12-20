# Capture: Move and Undo

Drafted from `inputs/undo.go` at revision 4c1e9b2: a data model `move-history`
for `Move`, and the `undo-move` operation as an `exposes` line on `game`, with
the error `NothingToUndo` exposed as a term. Both carry `from` with their symbol
and the revision. `game` now requires the data model.

`forma lint`: 0 errors, 1 warning. Check that `list-of Move` is the history the
game keeps, as the code's `Moves` field has it, and that the game's other
operations do not need the move history yet.

```json
{
  "skill": "capture",
  "base": "base",
  "lint": {
    "errors": 0,
    "warnings": 1
  },
  "source": "code",
  "drafts": [
    {
      "kind": "data-model",
      "node": "tic-tac-toe.move-history",
      "from": "game.Move @ 4c1e9b2"
    },
    {
      "kind": "signature",
      "node": "tic-tac-toe.game",
      "from": "game.Undo @ 4c1e9b2"
    }
  ],
  "impact": {
    "forma": "impact",
    "version": 2,
    "nodes": {
      "added": [
        {
          "id": "DM-01a2848b-e1e7-73f1-95b9-15a851550fa7",
          "kind": "data-model",
          "name": "tic-tac-toe.move-history"
        }
      ],
      "removed": [],
      "changed": [
        {
          "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
          "kind": "library",
          "name": "tic-tac-toe.game"
        }
      ]
    },
    "units": [
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
        "name": "tic-tac-toe.game"
      },
      {
        "id": "DM-01a2848b-e1e7-73f1-95b9-15a851550fa7",
        "name": "tic-tac-toe.move-history"
      },
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127",
        "name": "tic-tac-toe.play"
      }
    ],
    "evals": [
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127:contract:LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
        "why": "unit"
      },
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127:invariant:1",
        "why": "unit"
      },
      {
        "id": "DM-01a2848b-e1e7-73f1-95b9-15a851550fa7:invariant:1",
        "why": "added"
      },
      {
        "id": "FEAT-01a281ed-8e65-7670-8203-22d1ad76c70e:accept:1",
        "why": "unit"
      },
      {
        "id": "FEAT-01a281ed-8e65-7670-8203-22d1ad76c70e:accept:2",
        "why": "unit"
      },
      {
        "id": "FEAT-01a281ed-8e65-7672-8b45-0a8781b6a9ff:accept:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:contract:DM-01a281ed-8e65-766c-97f7-8528a6789e2c",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:contract:DM-01a2848b-e1e7-73f1-95b9-15a851550fa7",
        "why": "added"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:contract:LIB-01a281ed-8e65-766d-9c39-0f3594455a5b",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:invariant:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:promise:2",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:promise:3",
        "why": "added"
      }
    ],
    "lostRules": []
  },
  "lost": []
}
```
