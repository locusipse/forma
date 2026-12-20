# Capture: a pattern for game state

Drafted `patterns/game-state-library/pattern.json` from `inputs/play.go` at
revision 4c1e9b2: three rules, `PlayMove` as the good example and a version that
changes the board in place and returns a bool as the bad one. `forma lint` on it:
0 errors. The graph is as it was.

The request named no folder, so the pattern is in `patterns/game-state-library/`;
the author can move it.

Neither example has been built; build both before the pattern is used.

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
      "kind": "pattern",
      "file": "patterns/game-state-library/pattern.json",
      "from": "game.PlayMove @ 4c1e9b2"
    }
  ],
  "impact": {
    "forma": "impact",
    "version": 2,
    "nodes": {
      "added": [],
      "removed": [],
      "changed": []
    },
    "units": [],
    "evals": [],
    "lostRules": []
  },
  "lost": []
}
```
