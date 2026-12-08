# Shopping list export

Baseline v3. Source S1 is the operator’s shopping-list export brief. The operator approved the requirements and selected UTF-8. Predecessor: specs/shopping-list-export/v1/. This amendment strengthens TEST-2 for PRD-R2 without changing the requirement. The project directory was empty.

The user wants a plain-text copy of a shopping list. The acceptance boundary is the byte stream produced by a successful export. List creation, persistence and the choice of output destination are outside this brief.

| Requirement from S1 | Given | When | Then |
|---|---|---|---|
| PRD-R1 Provide the CLI command `groceries export`. | A list containing tea | The user invokes the command | The export contains the text tea followed by LF. |
| PRD-R2 Preserve insertion order. | tea then apples were inserted | The user exports | tea precedes apples. |
| PRD-R3 Preserve duplicate entries. | Tea was inserted twice | The user exports | Two tea entries appear. |
| PRD-R4 Encode plain text using UTF-8. | An entry reads café | The user exports | Its bytes are 63 61 66 c3 a9 followed by LF. |
| PRD-R5 Terminate each item with LF. | Two entries contain A and B | The user exports | The exact bytes are 41 0a 42 0a. |
| PRD-R6 Export an empty list as zero bytes. | The list is empty | The user exports | The exported length is zero. |
