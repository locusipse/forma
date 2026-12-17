# Shopping list export

Lightweight v4 regenerates Baseline v3 in `specs/shopping-list-export/v3/`.

## Outcome and scope

Source S1 is the operator’s shopping-list export brief, including the approved requirements and UTF-8 decision. The user can export the stored entries as plain text. Acceptance covers invocation and exported bytes. List creation, storage and output destination remain outside this specification.

| Requirement ID | Source | Acceptance check ID and action | Expected result |
|---|---|---|---|
| PRD-R1 | S1 | TEST-1 With tea, invoke `groceries export` | hex 74 65 61 0a |
| PRD-R2 | S1 | TEST-2 With tea then apples, invoke `groceries export` | hex 74 65 61 0a 61 70 70 6c 65 73 0a |
| PRD-R3 | S1 | TEST-3 With Tea twice, invoke `groceries export` | hex 54 65 61 0a 54 65 61 0a |
| PRD-R4 | S1 | TEST-4 With café ending in U+00E9, invoke `groceries export` | hex 63 61 66 c3 a9 0a |
| PRD-R5 | S1 | TEST-5 With A then B, invoke `groceries export` | hex 41 0a 42 0a |
| PRD-R6 | S1 | TEST-6 With no entries, invoke `groceries export` | zero exported bytes |

## Requirements

- PRD-R1 Provide the CLI command `groceries export`.
- PRD-R2 Preserve insertion order.
- PRD-R3 Preserve duplicates.
- PRD-R4 Encode plain text using UTF-8.
- PRD-R5 Append LF to every item.
- PRD-R6 Emit zero bytes for an empty list.

## Acceptance checks

Seed the entries shown, invoke the command, require success and compare the complete exported bytes. Each check below names the requirement it checks and the wrong output it rejects.

- TEST-1 (PRD-R1) catches: Missing command fails invocation.
- TEST-2 (PRD-R2) catches: Reversal and bytewise sorting both put apples first.
- TEST-3 (PRD-R3) catches: Deduplication loses a line.
- TEST-4 (PRD-R4) catches: Latin-1 writes e9.
- TEST-5 (PRD-R5) catches: Omitting the final LF loses the last 0a.
- TEST-6 (PRD-R6) catches: A blank line is one byte.

## Review

All six PRD and TEST IDs retain their v3 meanings and examples, row for row. In v3, TS-1 and TS-2 explain the command and writer behind these rows. LAY-1, LAY-2, T-001 and T-002 record proposed paths and build order there. The lightweight document carries their observable outcomes in its six rows.

Lightweight v4 finished after author review against the complete baseline. Each requirement traces to S1 and a check and each check to one requirement. The counterexamples identify a failing observation for each check. There are no open questions within the v3 acceptance boundary. Operator approval applies to the source requirements.
