# Gap check: tic-tac-toe

Four mechanical gaps from `forma query gaps` and three rubric findings. Each
has an edit, applied in place; read them as a diff.

Mechanical gaps:

- no-pattern at LIB-01a281ed-8e65-766d-9c39-0f3594455a5b/node.json, tic-tac-toe.rules: Added the pure-library pattern that the game and the other libraries name.
- no-contract at CLI-01a281ed-8e65-766f-8e7d-33caeceb1127/node.json, tic-tac-toe.play: Added uses "outcome" to the requires of the rules.
- unexposed at FEAT-01a281ed-8e65-7671-ac12-1695ca9f0813/node.json, tic-tac-toe.see-the-result: Changed the use of "winner" to the exposed "outcome".
- no-evals at FEAT-01a281ed-8e65-7672-8b45-0a8781b6a9ff/node.json, tic-tac-toe.start-a-new-game: Added the accept line: a finished game, a new game, an empty board and X to move.

Rubric findings:

- vague, tic-tac-toe.scoreboard: Sharpened the intent to a count of games won and gave record-win its input, result and promise.
- too-much, tic-tac-toe.app: Narrowed it to reading the square and drawing; removed decide-winner, which the rules own, and save-game.
- needs-children, tic-tac-toe.computer-player: Added children win-or-block and opening-preference for the ordered strategies.

`forma lint`: 0 errors, 2 warnings

```json
{
  "skill": "gap-check",
  "base": "base",
  "lint": {
    "errors": 0,
    "warnings": 2
  },
  "mechanical": [
    {
      "code": "no-pattern",
      "file": "LIB-01a281ed-8e65-766d-9c39-0f3594455a5b/node.json",
      "line": 1,
      "node": "tic-tac-toe.rules",
      "edit": "Added the pure-library pattern that the game and the other libraries name."
    },
    {
      "code": "no-contract",
      "file": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127/node.json",
      "line": 1,
      "node": "tic-tac-toe.play",
      "edit": "Added uses \"outcome\" to the requires of the rules."
    },
    {
      "code": "unexposed",
      "file": "FEAT-01a281ed-8e65-7671-ac12-1695ca9f0813/node.json",
      "line": 1,
      "node": "tic-tac-toe.see-the-result",
      "edit": "Changed the use of \"winner\" to the exposed \"outcome\"."
    },
    {
      "code": "no-evals",
      "file": "FEAT-01a281ed-8e65-7672-8b45-0a8781b6a9ff/node.json",
      "line": 1,
      "node": "tic-tac-toe.start-a-new-game",
      "edit": "Added the accept line: a finished game, a new game, an empty board and X to move."
    }
  ],
  "rubric": [
    {
      "finding": "vague",
      "node": "tic-tac-toe.scoreboard",
      "edit": "Sharpened the intent to a count of games won and gave record-win its input, result and promise."
    },
    {
      "finding": "too-much",
      "node": "tic-tac-toe.app",
      "edit": "Narrowed it to reading the square and drawing; removed decide-winner, which the rules own, and save-game."
    },
    {
      "finding": "needs-children",
      "node": "tic-tac-toe.computer-player",
      "edit": "Added children win-or-block and opening-preference for the ordered strategies."
    }
  ],
  "impact": {
    "forma": "impact",
    "version": 2,
    "nodes": {
      "added": [
        {
          "id": "LIB-01a281f9-26c1-7637-84c4-48440947a61a",
          "kind": "library",
          "name": "tic-tac-toe.computer-player.opening-preference"
        },
        {
          "id": "LIB-01a281f9-26c1-7636-975c-595706e02066",
          "kind": "library",
          "name": "tic-tac-toe.computer-player.win-or-block"
        }
      ],
      "removed": [],
      "changed": [
        {
          "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214",
          "kind": "library",
          "name": "tic-tac-toe.app"
        },
        {
          "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127",
          "kind": "command-line",
          "name": "tic-tac-toe.play"
        },
        {
          "id": "LIB-01a281ed-8e65-766d-9c39-0f3594455a5b",
          "kind": "library",
          "name": "tic-tac-toe.rules"
        },
        {
          "id": "LIB-01a281ee-7fab-716e-9147-57a51ad2c929",
          "kind": "library",
          "name": "tic-tac-toe.scoreboard"
        },
        {
          "id": "FEAT-01a281ed-8e65-7671-ac12-1695ca9f0813",
          "kind": "feature",
          "name": "tic-tac-toe.see-the-result"
        },
        {
          "id": "FEAT-01a281ed-8e65-7672-8b45-0a8781b6a9ff",
          "kind": "feature",
          "name": "tic-tac-toe.start-a-new-game"
        }
      ]
    },
    "units": [
      {
        "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214",
        "name": "tic-tac-toe.app"
      },
      {
        "id": "LIB-01a281f9-26c1-7637-84c4-48440947a61a",
        "name": "tic-tac-toe.computer-player.opening-preference"
      },
      {
        "id": "LIB-01a281f9-26c1-7636-975c-595706e02066",
        "name": "tic-tac-toe.computer-player.win-or-block"
      },
      {
        "id": "LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
        "name": "tic-tac-toe.game"
      },
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127",
        "name": "tic-tac-toe.play"
      },
      {
        "id": "LIB-01a281ed-8e65-766d-9c39-0f3594455a5b",
        "name": "tic-tac-toe.rules"
      },
      {
        "id": "LIB-01a281ee-7fab-716e-9147-57a51ad2c929",
        "name": "tic-tac-toe.scoreboard"
      }
    ],
    "evals": [
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127:contract:LIB-01a281ed-8e65-766d-9c39-0f3594455a5b",
        "why": "added"
      },
      {
        "id": "CLI-01a281ed-8e65-766f-8e7d-33caeceb1127:contract:LIB-01a281ed-8e65-766e-b832-7a397c4ca002",
        "why": "unit"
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
        "id": "FEAT-01a281ed-8e65-7671-ac12-1695ca9f0813:accept:1",
        "why": "unit"
      },
      {
        "id": "FEAT-01a281ed-8e65-7671-ac12-1695ca9f0813:accept:2",
        "why": "unit"
      },
      {
        "id": "FEAT-01a281ed-8e65-7671-ac12-1695ca9f0813:contract:LIB-01a281ed-8e65-766d-9c39-0f3594455a5b",
        "why": "changed"
      },
      {
        "id": "FEAT-01a281ed-8e65-7672-8b45-0a8781b6a9ff:accept:1",
        "why": "added"
      },
      {
        "id": "LIB-01a281ed-8e65-766d-9c39-0f3594455a5b:contract:DM-01a281ed-8e65-766c-97f7-8528a6789e2c",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766d-9c39-0f3594455a5b:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ed-8e65-766d-9c39-0f3594455a5b:promise:2",
        "why": "unit"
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
        "id": "LIB-01a281ee-7fab-716e-9147-57a51ad2c929:invariant:1",
        "why": "changed"
      },
      {
        "id": "LIB-01a281ee-7fab-716e-9147-57a51ad2c929:promise:1",
        "why": "added"
      },
      {
        "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214:contract:DM-01a281ed-8e65-766c-97f7-8528a6789e2c",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214:invariant:1",
        "why": "removed"
      },
      {
        "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214:promise:1",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214:promise:2",
        "why": "unit"
      },
      {
        "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214:promise:3",
        "why": "removed"
      },
      {
        "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214:promise:4",
        "why": "removed"
      },
      {
        "id": "LIB-01a281f9-26c1-7636-975c-595706e02066:invariant:1",
        "why": "added"
      },
      {
        "id": "LIB-01a281f9-26c1-7637-84c4-48440947a61a:invariant:1",
        "why": "added"
      }
    ],
    "lostRules": [
      {
        "kind": "invariant",
        "text": "Nothing is saved until a game has ended.",
        "node": {
          "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214",
          "kind": "library",
          "name": "tic-tac-toe.app"
        }
      },
      {
        "kind": "promise",
        "text": "A finished game is written to the saved-games file.",
        "node": {
          "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214",
          "kind": "library",
          "name": "tic-tac-toe.app"
        }
      },
      {
        "kind": "promise",
        "text": "A line of three equal marks names its mark as the winner.",
        "node": {
          "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214",
          "kind": "library",
          "name": "tic-tac-toe.app"
        }
      },
      {
        "kind": "term",
        "text": "decide-winner",
        "node": {
          "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214",
          "kind": "library",
          "name": "tic-tac-toe.app"
        }
      },
      {
        "kind": "term",
        "text": "save-game",
        "node": {
          "id": "LIB-01a281ee-7fab-716f-84d1-64a82b097214",
          "kind": "library",
          "name": "tic-tac-toe.app"
        }
      },
      {
        "kind": "invariant",
        "text": "Scores are right.",
        "node": {
          "id": "LIB-01a281ee-7fab-716e-9147-57a51ad2c929",
          "kind": "library",
          "name": "tic-tac-toe.scoreboard"
        }
      },
      {
        "kind": "term",
        "text": "score",
        "node": {
          "id": "LIB-01a281ee-7fab-716e-9147-57a51ad2c929",
          "kind": "library",
          "name": "tic-tac-toe.scoreboard"
        }
      }
    ]
  },
  "lost": [
    {
      "kind": "invariant",
      "text": "Nothing is saved until a game has ended.",
      "node": "tic-tac-toe.app",
      "request": "The too-much finding on app: its edit removed decide-winner and save-game, so what they stated goes with them."
    },
    {
      "kind": "promise",
      "text": "A finished game is written to the saved-games file.",
      "node": "tic-tac-toe.app",
      "request": "The too-much finding on app: its edit removed decide-winner and save-game, so what they stated goes with them."
    },
    {
      "kind": "promise",
      "text": "A line of three equal marks names its mark as the winner.",
      "node": "tic-tac-toe.app",
      "request": "The too-much finding on app: its edit removed decide-winner and save-game, so what they stated goes with them."
    },
    {
      "kind": "term",
      "text": "decide-winner",
      "node": "tic-tac-toe.app",
      "request": "The too-much finding on app: its edit removed decide-winner and save-game, so what they stated goes with them."
    },
    {
      "kind": "term",
      "text": "save-game",
      "node": "tic-tac-toe.app",
      "request": "The too-much finding on app: its edit removed decide-winner and save-game, so what they stated goes with them."
    },
    {
      "kind": "invariant",
      "text": "Scores are right.",
      "node": "tic-tac-toe.scoreboard",
      "request": "The vague finding on scoreboard: its edit sharpened the intent to a count of games won and replaced score with record-win."
    },
    {
      "kind": "term",
      "text": "score",
      "node": "tic-tac-toe.scoreboard",
      "request": "The vague finding on scoreboard: its edit sharpened the intent to a count of games won and replaced score with record-win."
    }
  ]
}
```
