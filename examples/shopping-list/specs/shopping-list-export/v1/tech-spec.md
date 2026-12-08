# Design

- TS-1 The command entry point recognizes the two-word invocation and passes the shopping list to the writer in insertion order, retaining every occurrence (PRD-R1, PRD-R2, PRD-R3).
- TS-2 For each occurrence the writer emits its UTF-8 bytes followed by byte 0a. It writes nothing before or after the loop. An empty list therefore produces zero bytes (PRD-R4, PRD-R5, PRD-R6).
