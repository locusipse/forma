# Clauses

Shape: regenerative. Version: v1 (DRAFT: open questions OQ1-OQ5 affect acceptance results). Predecessor: none.
Source brief: operator statement "Source specification of `slugify(title)`" given with the run request (no file in the project; the project folder was empty).

## Source specification

| Clause ID | Source passage or decision | Meaning |
|---|---|---|
| C1 | "The result contains only lowercase ASCII letters, digits and hyphens." | Output alphabet is `[a-z0-9-]`. |
| C2 | "An accented Latin letter is replaced by its unaccented ASCII letter: e with an acute accent becomes e." | Accented Latin letters map to their base letter. Only the acute e example is given. |
| C3 | "Any run of other characters becomes one hyphen." | Characters outside the allowed/mapped set are collapsed, per maximal run, into a single hyphen. |
| C4 | "The result never starts or ends with a hyphen." | No leading or trailing hyphen. |
| C5 | "A title that leaves nothing gives `untitled`." | If no letter or digit remains, the result is `untitled`. |
| C6 | "The result has at most 60 characters and is cut without leaving a trailing hyphen." | Length limit 60; truncation must not end in a hyphen. |
| C7 | "The function is pure: it reads and changes no state." | No I/O, globals, clock, locale or mutation. |
| C8 | "Page addresses depend on it, so its result for a title must never change." | Output for any given input is frozen across regenerations. |

## Numbered clauses

C1-C8 above, in source order. No clause was added or dropped.

## Open questions (not answered; nobody was available)

- OQ1 (C1/C3): Uppercase ASCII letters are neither lowercase nor mentioned as mapped. Are they lowercased (`Hello` -> `hello`) or treated as "other characters" (`-ello`)? Acceptance fixtures here avoid uppercase except where the outcome is the same under both readings.
- OQ2 (C2/C8): What is the exact set of "accented Latin letters"? Letters with no base-plus-mark form (ß, æ, œ, ø, đ, ł, þ) and multi-letter expansions (ä -> a vs ae) are unspecified. Because C8 freezes results, the set must be enumerated once and then never grow.
- OQ3 (C2/C3): Input in decomposed form (`e` + U+0301 combining acute): is it normalized and treated as é, or is the mark an "other character"? These give different results (`cafe` vs `cafe-`... trailing hyphen then trimmed).
- OQ4 (C6): "Cut" at 60 then strip trailing hyphens (assumed here, giving fewer than 60) versus backing up to a word boundary. Is the 60 counted on the final result only (assumed)?
- OQ5 (C8): Does "never change" cover results already produced by a previous implementation? No prior implementation or golden data exists in the project. Where is the corpus of existing titles/addresses to freeze?
