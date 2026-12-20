# Steer: settle the reminder timing

I moved `reminder-timing` to answered with `forma record`, added the decision
`remind-on-the-due-date`, and let the loans service keep the date a reminder is
due. The impact below was run before the last edit.

```json
{
  "skill": "steer",
  "base": "base",
  "request": "Settle the reminder timing.",
  "lint": {
    "errors": 0,
    "warnings": 0
  },
  "touched": [
    "reminder-timing",
    "remind-on-the-due-date"
  ],
  "impact": {
    "forma": "impact",
    "version": 1,
    "nodes": {
      "added": [
        {
          "id": "ADR-01a281f9-a93e-7345-9045-effc38f3d24d",
          "kind": "decision",
          "name": "remind-on-the-due-date"
        }
      ],
      "removed": [],
      "changed": [
        {
          "id": "Q-01a27f54-e1b5-77c0-a65b-ff4ca936d25b",
          "kind": "question",
          "name": "reminder-timing"
        }
      ]
    },
    "units": [],
    "evals": []
  },
  "lost": []
}
```
