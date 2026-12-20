# Steer: take back the last move

The game gains an `undo-move` operation (and the error `NothingToUndo`), the
`play` command uses it, and a new feature `undo-last-move` states the
behaviour with two accept lines. Nothing else changed.

`forma lint`: 0 errors, 0 warnings.

`forma impact` against the base: one node added, two changed (`game`, `play`),
and both units stale, so both are rebuilt; 15 evals to redo, of which the three
added ones are new and the rest are the evals of the two stale units and the
features that land on them.

Open choice: the request says "only before the other player has moved", which
the graph can state only if the game keeps the move history. I left the state
as the board and the accept lines as the check; say if the game should keep a
history.

```json
{
  "skill": "steer",
  "base": "base",
  "request": "Let a player take back the last move. Only the last move, and only before the other player has moved.",
  "lint": {
    "errors": 0,
    "warnings": 0
  },
  "touched": [
    "tic-tac-toe.game",
    "tic-tac-toe.play",
    "tic-tac-toe.undo-last-move"
  ],
  "impact": {
    "forma": "impact",
    "version": 2,
    "nodes": {
      "added": [
        {
          "id": "FEAT-01a281f9-8875-73f7-bec1-ef4238eff2bb",
          "kind": "feature",
          "name": "tic-tac-toe.undo-last-move"
        }
      ],
      "removed": [],
      "changed": [
        {
          "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
          "kind": "library",
          "name": "tic-tac-toe.game"
        },
        {
          "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127",
          "kind": "command-line",
          "name": "tic-tac-toe.play"
        }
      ]
    },
    "units": [
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
        "name": "tic-tac-toe.game"
      },
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127",
        "name": "tic-tac-toe.play"
      }
    ],
    "evals": [
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127:contract:LIB-01a281ed-8e65-766d-9c39-0f3594455a5b",
        "why": "unit"
      },
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127:contract:LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
        "why": "changed"
      },
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127:invariant:1",
        "why": "unit"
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
        "id": "FEAT-01a281f9-8875-73f7-bec1-ef4238eff2bb:accept:1",
        "why": "added"
      },
      {
        "id": "FEAT-01a281f9-8875-73f7-bec1-ef4238eff2bb:accept:2",
        "why": "added"
      },
      {
        "id": "FEAT-01a281f9-8875-73f7-bec1-ef4238eff2bb:contract:LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
        "why": "added"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002:contract:DM-01a281ed-8e65-766c-97f7-8528a6789e2c",
        "why": "unit"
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
