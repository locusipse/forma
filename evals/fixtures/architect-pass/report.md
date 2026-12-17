# Architect: tic-tac-toe

Nobody could answer, so I decided nothing and recorded each stop as a question.
The cursor visited `play`, `rules`, `game` and `app`, in the order of the one gap
`forma query gaps` lists (the edge of `play` to `rules`) and then the flagged
node and the library that reads, draws, judges and saves.

- `tic-tac-toe.play`: `requires "tic-tac-toe.rules"` names nothing it uses.
  Question `play-uses-rules`, recommending `outcome` and `next-player`.
- `tic-tac-toe.game`: flagged, and nothing checks its invariant against a move
  out of turn. Question `game-flag`.
- `tic-tac-toe.app`: reads, draws, judges, tracks and saves; the rules library
  already judges. Question `app-jobs`, recommending a split. This follows the
  accepted decision `terminal-only`: the drawing is a thin layer over text.

`forma lint`: 0 errors, 1 warning (the gap of `play`, not yet changed).
`forma impact` against the base: three nodes added, none changed.

```json
{
  "skill": "architect",
  "base": "/tmp/base.k7",
  "lint": {
    "errors": 0,
    "warnings": 1
  },
  "mode": "recorded",
  "visited": [
    "tic-tac-toe.play",
    "tic-tac-toe.rules",
    "tic-tac-toe.game",
    "tic-tac-toe.app"
  ],
  "stops": [
    {
      "node": "tic-tac-toe.app",
      "stop": "too-much",
      "question": "tic-tac-toe.app-jobs",
      "edit": null
    },
    {
      "node": "tic-tac-toe.play",
      "stop": "no-contract",
      "question": "tic-tac-toe.play-uses-rules",
      "edit": null
    },
    {
      "node": "tic-tac-toe.game",
      "stop": "flagged",
      "question": "tic-tac-toe.game-flag",
      "edit": null
    }
  ],
  "impact": {
    "forma": "impact",
    "version": 1,
    "nodes": {
      "added": [
        {
          "id": "Q-01a2848b-6e74-763f-b928-bf487a165b52",
          "kind": "question",
          "name": "tic-tac-toe.app-jobs"
        },
        {
          "id": "Q-01a2848b-6e74-7641-8e8b-19d975a91479",
          "kind": "question",
          "name": "tic-tac-toe.game-flag"
        },
        {
          "id": "Q-01a2848b-6e74-7640-b89d-40be3df49758",
          "kind": "question",
          "name": "tic-tac-toe.play-uses-rules"
        }
      ],
      "removed": [],
      "changed": []
    },
    "units": [],
    "evals": []
  }
}
```
