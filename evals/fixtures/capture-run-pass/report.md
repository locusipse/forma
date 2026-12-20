# Capture: refused moves

Drafted one decision from `inputs/run.txt`: what a refused move prints, and why
the first two runs' output was wrong. I left out the guess about `q` and the end
of input: the run called the first a guess and gave no reason for the second.

`forma lint`: 0 errors, 1 warning (the gap of `play` the graph already had).
Check the message text against what you want the game to say.

```json
{
  "skill": "capture",
  "base": "base",
  "lint": {
    "errors": 0,
    "warnings": 1
  },
  "source": "run",
  "drafts": [
    {
      "kind": "decision",
      "node": "tic-tac-toe.refused-move-message",
      "from": "inputs/run.txt, the choice about refused moves"
    }
  ],
  "impact": {
    "forma": "impact",
    "version": 2,
    "nodes": {
      "added": [
        {
          "id": "ADR-01a2848b-e1c2-7663-b13d-4c45ccc1ccf4",
          "kind": "decision",
          "name": "tic-tac-toe.refused-move-message"
        }
      ],
      "removed": [],
      "changed": []
    },
    "units": [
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
      }
    ],
    "lostRules": []
  },
  "lost": []
}
```
