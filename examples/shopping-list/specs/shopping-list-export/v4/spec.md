# Shopping list export

Lightweight v4 regenerates Baseline v3 in `specs/shopping-list-export/v3/`. Source S1 is the operator’s shopping-list export brief, including the approved requirements and UTF-8 decision. The user can export the stored entries as plain text. Acceptance covers invocation and exported bytes. List creation, storage and output destination remain outside this specification.

Seed the entries shown, invoke the command, require success and compare the complete exported bytes. The two middle columns define the requirement and its check.

| Requirement ID | Requirement | Acceptance check | Counterexample caught |
|---|---|---|---|
| PRD-R1 | Provide the CLI command `groceries export`. | TEST-1 With tea, that invocation exports hex 74 65 61 0a. | Missing command fails invocation. |
| PRD-R2 | Preserve insertion order. | TEST-2 With tea then apples, expect hex 74 65 61 0a 61 70 70 6c 65 73 0a. | Reversal and bytewise sorting both put apples first. |
| PRD-R3 | Preserve duplicates. | TEST-3 With Tea twice, expect hex 54 65 61 0a 54 65 61 0a. | Deduplication loses a line. |
| PRD-R4 | Encode plain text using UTF-8. | TEST-4 With café ending in U+00E9, expect hex 63 61 66 c3 a9 0a. | Latin-1 writes e9. |
| PRD-R5 | Append LF to every item. | TEST-5 With A then B, expect hex 41 0a 42 0a. | Omitting the final LF loses the last 0a. |
| PRD-R6 | Emit zero bytes for an empty list. | TEST-6 With no entries, expect zero exported bytes. | A blank line is one byte. |

## Version mapping and review

All six PRD and TEST IDs retain their v3 meanings and examples, row for row. In v3, TS-1 and TS-2 explain the command and writer behind these rows. LAY-1, LAY-2, T-001 and T-002 record proposed paths and build order there. The lightweight document carries their observable outcomes in its six rows.

Lightweight v4 finished after author review against the complete baseline. Each requirement traces to S1 and a check and each check to one requirement. The counterexamples identify a failing observation for each check. There are no open questions within the v3 acceptance boundary. Operator approval applies to the source requirements.
