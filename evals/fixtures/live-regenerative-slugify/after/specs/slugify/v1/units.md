# Units

Shape: regenerative. Version: v1 (DRAFT). Sources: [clauses.md](clauses.md), [requirements.md](requirements.md).

## Replaceable units and boundaries

| Unit ID | Requirements | Inputs and interface | Preserved state | Acceptance checks |
|---|---|---|---|---|
| U1 `slugify` | PRD-R1..PRD-R8 | `slugify(title: string) -> string`. Single argument, single return, language of the implementation is free. | None at runtime (pure). Across regeneration: the golden corpus `golden/slugify.tsv` (input, output), the enumerated accent table (OQ2), and the public name/signature, because page addresses depend on them. | CHK-1..CHK-10 |

The unit is replaceable: any fresh implementation may be generated from these files, provided it passes every check.

## Regeneration acceptance checks

Each check gives input -> expected output and the plausible wrong implementation it catches.

| Check | Req | Fixture and expectation | Catches |
|---|---|---|---|
| CHK-1 | PRD-R1 | Property: for a set of mixed inputs (ASCII punctuation, emoji, `日本語`, `naïve café`, digits, tabs) result matches `^[a-z0-9-]+$`. | Implementation leaking non-ASCII or uppercase. |
| CHK-2 | PRD-R2 | `café` -> `cafe`; `crème brûlée` -> `creme-brulee`; `éé` -> `ee`. | Dropping the accented letter (`caf`) or turning it into a hyphen (`caf`, `cr-me`). |
| CHK-3 | PRD-R3 | `a  b` -> `a-b`; `a !? b` -> `a-b`; `a--b` -> `a-b`; `a-_-b` -> `a-b`. | One hyphen per character (`a--b`). |
| CHK-4 | PRD-R4 | `  hello  ` -> `hello`; `--x--` -> `x`; `!a!` -> `a`. | Leaving edge hyphens. |
| CHK-5 | PRD-R5 | `` -> `untitled`; `!!!` -> `untitled`; `---` -> `untitled`; `日本語` -> `untitled`; `   ` -> `untitled`. | Returning an empty string or `-`. Also: `0` -> `0` (digit alone is not empty; catches falsy-zero tests). |
| CHK-6 | PRD-R6 | 61 times `a` -> 60 times `a`; 60 times `a` unchanged; `a`x59 + space + `b`x10 -> `a`x59 (cut at 60 lands on the hyphen, which is removed, length 59). | Not truncating; truncating to 59 always; leaving trailing hyphen; word-boundary backing that would give a different length on other fixtures. |
| CHK-7 | PRD-R6 | `a`x58 + `!!!` + `b`x10 -> `a`x58 + `-b` (length 60 ends in `b`). | Trimming before the cut only. |
| CHK-8 | PRD-R7 | Call twice with the same title: identical. Call after other titles in any order: identical. Run under two different locales (e.g. tr_TR, C) and a changed clock: identical; static scan shows no I/O or global writes. | Memoizing/counters (e.g. de-duplicating with `-2`), locale-sensitive lowercasing. |
| CHK-9 | PRD-R8 | Replay the golden corpus: every row equals its recorded output. The corpus is seeded with the fixtures above and is extended only by adding rows, never by changing outputs. | Any regenerated implementation that differs on a previously produced address. |
| CHK-10 | PRD-R1, PRD-R3 | Output of CHK-9 corpus never contains `--`. | Collapse bug appearing only after accent mapping. |

Fixtures depending on OQ1-OQ3 (uppercase, ß/æ/ø, decomposed accents) are deliberately not asserted until the question is answered; they are added to the corpus once decided.

## What must survive regeneration, and equivalence

Must survive: the function name and signature, the output for every title ever produced (golden corpus), the accent table once fixed, and purity. A fresh implementation is equivalent if and only if it passes CHK-1..CHK-10, in particular byte-identical results on the golden corpus. Passing the requirements without the corpus is not enough.

## Traceability and review

Forward: source -> clause -> requirement -> unit -> check.

| Source clause | Requirement | Unit | Checks |
|---|---|---|---|
| C1 | PRD-R1 | U1 | CHK-1, CHK-10 |
| C2 | PRD-R2 | U1 | CHK-2 |
| C3 | PRD-R3 | U1 | CHK-3, CHK-10 |
| C4 | PRD-R4 | U1 | CHK-4, CHK-6, CHK-7 |
| C5 | PRD-R5 | U1 | CHK-5 |
| C6 | PRD-R6 | U1 | CHK-6, CHK-7 |
| C7 | PRD-R7 | U1 | CHK-8 |
| C8 | PRD-R8 | U1 | CHK-9 |

Backward: every check cites a requirement; every requirement cites a clause; U1 cites requirements. No clause dropped, no unit or requirement without origin. Assumptions A1, A2 and the trim-after-cut rule are additions marked as assumptions, not source facts.

Review result: self-review by the author only; no independent or operator review took place. Version reviewed: v1 draft. Status: DRAFT, not finished, because OQ1-OQ5 change acceptance results (uppercase, accent set, decomposed input, truncation rule, existing corpus). No code was generated.
