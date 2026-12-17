# Tic-tac-toe, first draft

I wrote a rough graph from the description: one system, three components
(the board, the rules, the play command) and three features, each with accept
lines. The graph has no base: it is new.

Questions for you, first: whether to keep score between games, and whether a
computer should ever play. The description left both for later, so I asked and
decided nothing.

`forma lint`: 0 errors, 5 warnings. The warnings are the mechanical gaps: three
components follow no pattern and two features name no `uses`.

```json
{
  "skill": "author",
  "base": null,
  "lint": {"errors": 0, "warnings": 5},
  "system": "tic-tac-toe",
  "components": ["board", "rules", "play"],
  "features": ["place-a-mark", "see-the-result", "start-a-new-game"],
  "questions": ["keep-score", "play-the-computer"]
}
```
