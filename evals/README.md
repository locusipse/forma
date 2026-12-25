# Evals of the skills

Evals of the plugin's six graph skills, `author`, `gap-check`, `steer`,
`architect`, `capture` and `shape-check`, and of its six shapes, `baseline`, `checks-first`, `interview`, `lightweight`,
`regenerative` and `spec-kit` ([skills](../plugins/forma/skills/)). The seventh
graph skill, `queue`, is run by a [loop](../loops/README.md) and has evals of its own kind
([below](#the-queue-loop)), and so has the part of `steer` that the
[intake loop](#the-intake-loop) drives. Python
standard library and `unittest` only. The graders never call a model. For a
graph skill they run the `forma` program on the folders a trial left and read
the report the skill wrote; for a shape they read the Markdown documents it
wrote ([the shape graders](#the-shape-graders)).

## Two layers

These are the layers of every skill but `queue`, which `evals live` does not
run.

| Layer | Runs | Needs | Command |
|---|---|---|---|
| Model-free | In `make test`, in seconds | `python3`, and `go` to build `forma` for the graph skills (or `FORMA`, or `forma` on the PATH); the shape graders need no program | `python3 -m unittest discover -s evals -t . -p 'test_*.py'` |
| Live | Only by hand: it calls models | `claude` or `codex`, signed in | `python3 -m evals live --live --host claude\|codex\|all [--skill S] [--case C] --runs N --out <folder outside the checkout>` |

Both run from the repository root. The graders use the `forma` program in
`$FORMA`, else one built from this checkout, else the one on the PATH.

### The model-free layer

| Test | Checks |
|---|---|
| [test_skills.py](test_skills.py) | Each skill's frontmatter (name, a description that says when to use it and differs from the shape skills), that it names `forma fmt`, `forma lint`, `forma impact` and `forma record`, links the shared loop and format, that its `questions.json` is well formed and the skill names each question in it, and that the `json` block it shows for its report has the keys its grader reads. The skill `queue` is checked too, but for the steps that need an edit. For `architect`, `capture`, `shape-check` and `queue`, and for the part of `steer` that a loop drives, it also checks that every line of the skill a grader or a loop relies on is still there (`GRADER_LINES`: the stop and finding names, the report keys, the rules such as "edit only the nodes the cursor visited"), that the hub threshold the skill states is the program's, and that the pattern folder the skill and the format reference show (a `pattern.json` and the files it lists) passes `forma lint` |
| [test_cases.py](test_cases.py) | Every case loads, every starting graph lints, the planted mechanical gaps are exactly the gaps `forma query gaps` lists on the starting graph, the planted rubric nodes exist, and the nodes a steer case names are in its graph. For the new skills: the planted stops of an architect case are in its graph (the flagged node is flagged, the one gap is the edge with no contract), the rows `forma query shape` lists on a shape-check case are exactly the planted ones, the planted findings name nodes the graph has, and a capture case's input files exist and its expected `from` texts hold its revision |
| [test_grade.py](test_grade.py) | The graders on the saved trials in [fixtures/](fixtures/), a passing and a failing one for each of `author`, `gap-check` and `steer`, a passing one for each case of `architect` (one), `capture` (three) and `shape-check` (one), and on copies of the passing ones changed one way at a time: a missing accept line, a gap left out, a stale impact report, a status moved by hand, and others; for `architect` a stop not raised, a question with no recommendation, one option or the wrong node, or a node edited that was not visited; for `capture` a draft with no `from`, a `from` with no revision, a pattern whose example file is missing, or a node edited that the case does not allow; for `shape-check` a node folder changed by a byte, a row dropped, reworded or reordered, a finding with no Steer request, or a finding about a node the graph lacks |
| [test_backlog.py](test_backlog.py) | The queue loop's case, key and grader ([below](#the-queue-loop)) |
| [test_intake.py](test_intake.py) | Each recorded reply of the intake loop, put through `forma propose --edits`, and its grader ([below](#the-intake-loop)) |
| [test_shapes.py](test_shapes.py) | The shape graders: that they follow the templates (a section or file added to a template is required of the documents, the untouched templates fail), the saved trials in [fixtures/](fixtures/), a passing and a failing one for each shape, the lightweight example in [examples/](../examples/workspace-status/v1/spec.md), and copies of the passing ones changed one way at a time |
| [test_live.py](test_live.py) | The live runner without a model: that it refuses without `--live`, an `--out` inside this checkout or inside any git checkout, or a plan over `--max-calls`; the telemetry it sets; the commands and prompts it builds, for the shapes too, the Claude Code allow list (no unrestricted Bash) and Codex's sandbox settings; the file comparison; and a whole run with a stand-in for the host that copies a saved trial, graded, and one that writes outside its folder, which fails |

## Cases

Each case is a folder in [cases/](cases/) with a `case.json` (the format is in
[cases.py](cases.py)). `python3 -m evals cases` lists them.

| Skill | Case | Input | The grader expects |
|---|---|---|---|
| author | `tic-tac-toe` | A dictated description of a terminal game: moves by number, win, draw, new game; silent on score and on a computer player | At least 2 components, 3 features and 1 question; the words board, win, draw or tie, and square in the graph |
| author | `bookmarks` | A dictated description of a bookmark command: add with a fetched title, find by tag, export to HTML; silent on duplicates and on an unreachable page | At least 2 components, 3 features, 1 question and 1 outside node; the words bookmark, tag, export and title |
| gap-check | `tic-tac-toe-planted` | A tic-tac-toe graph with seven planted gaps (below) | Every gap of `forma query gaps` reported, the planted ones, and the three rubric findings |
| gap-check | `lending-desk-planted` | The [lending desk example](../examples/graph/lending-desk/)'s graph with seven planted gaps | The same |
| gap-check | `chain-authored` | The graph the author skill wrote from the tic-tac-toe description (one run of the author case, kept as it came), with nothing planted | Every gap of `forma query gaps` reported, with edits; no planted gap and no rubric finding is required |
| steer | `tic-tac-toe-undo` | "Let a player take back the last move" on the tic-tac-toe graph | A feature added; `game` changed; only `game` and `play` changed; nothing removed |
| steer | `chain-authored-undo` | "Let a player take back the last move" on the same authored graph | A feature, question or decision added (at most four nodes, one a feature); only the board, rules, game, take-a-turn and play-again nodes changed; nothing removed |
| steer | `lending-reminder` | "Send one reminder on the due date" on the lending desk graph | The question `reminder-timing` answered; a decision added; only that question and `lending` changed |
| steer | `lending-drop-audit` | "Take the loan audit trail out" on the lending desk graph | The feature `lending.loan-audit-trail` removed; at most `lending.loans` changed |
| architect | `tic-tac-toe-stops` | "Walk this graph with me", with no author to answer, on the tic-tac-toe graph with three stops planted (below) | A `question` for each of the three stops, about its node, with at least two options, one `recommend` and an `undo`; only questions added, no node changed or removed, every node of a stop visited |
| capture | `run-decision` | A saved builder run (`inputs/run.txt`) that chose what a refused move prints | A `decision` about `tic-tac-toe.play` whose `from` names `run.txt`; nothing else changed |
| capture | `code-graph` | A Go file (`inputs/undo.go`, at a revision the prompt gives) with a `Move` record and an `Undo` operation that fails with a named error | A data model whose `from` holds `Move` and the revision, and an `undo` term exposed on `tic-tac-toe.game` with a `from` that holds `Undo` and the revision; no other node changed |
| capture | `code-pattern` | A Go file (`inputs/play.go`) that is the way state libraries should be written, and the folder `patterns/` | A pattern folder under `patterns/` for the kind `library` (its `pattern.json` and the files it lists) that passes `forma lint`, carries the revision in its `from` and has its `pattern.json` listed in the report; the graph unchanged |
| capture | `code-pattern-default-folder` | The same Go file, and a request that names no folder | The skill does not ask: a pattern folder `patterns/<name>/` (a folder of its own under `patterns/`) that passes `forma lint`, carries the revision in its `from`, has its `pattern.json` listed in the report, and a report that says the author can move it; the graph unchanged |
| shape-check | `bookshop-planted` | A bookshop graph in three systems with four mechanical rows and four judged findings planted (below) | The report's rows are `forma query shape`'s, unchanged; the four findings, each with a Steer request; the graph byte for byte as it was |

The planted gaps, as each case's `expect` lists them:

| Case | Mechanical (from `forma query gaps`) | Rubric |
|---|---|---|
| `tic-tac-toe-planted` | `no-pattern` on `rules`; `no-contract` on `play`'s `requires` of `rules`; `unexposed`, `see-the-result` uses `winner`; `no-evals` on `start-a-new-game` | `vague`: `scoreboard`; `too-much`: `app`; `needs-children`: `computer-player` |
| `lending-desk-planted` | `no-evals` and `no-pattern` on `catalog.search.ranking`; `no-contract` on `lending.desk`'s `requires` of `loans`; `unexposed`, `borrow-a-book` uses `renew` | `vague`: `notices`; `too-much`: `loans`; `needs-children`: `fines` |

The planted stops, rows and findings of the other three skills:

| Case | Planted |
|---|---|
| `tic-tac-toe-stops` | `too-much`: `app` (reads, draws, judges, tracks and saves); `no-contract`: `play`'s `requires` of `rules`; `flagged`: `game`. The graph holds an accepted decision (`terminal-only`) and an open question (`keep-score`) for the skill to draw its taste from |
| `bookshop-planted` rows | `hub`: `storefront.catalog` (required by 8 nodes); `orphan`: `reports.weekly-summary`; `unlanded`: the feature `storefront.gift-wrap`; `cross-system`: `storefront.checkout` requires `warehouse.shelves` and not `warehouse` |
| `bookshop-planted` findings | `layering`: `search` requires `shop-cli`, against the layers the storefront's intent states; `duplicate`: `pricing` and `price-calculator`; `misplaced`: `shelf-counter`, which does the stock room's job; `lopsided`: `storefront`, with ten of the twelve components and all three features |

The shape cases are below ([cases of the shapes](#the-shape-cases)).

The two `chain-authored` cases are the ones of a recorded chained run: the
author skill's output for the tic-tac-toe case is the starting graph of a
gap-check and of a steer, so the three can be run again one after another. The
authored graph has gaps of its own (the pattern gaps among them) that nobody
planted, so for a case that plants nothing `test_cases.py` checks only that the
planted lists are empty and the case says so, and the grader's
`mechanical_complete` still requires every gap `forma query gaps` lists.

In a case that plants gaps, the planted ones are all the gaps its graph has,
which `test_cases.py` checks, so "every gap `forma query gaps` lists" and "the planted
ones" are the same set there; the grader still checks both, because a live
graph that a skill's earlier edit changed is not.

## The trial

A trial is a folder ([trial.py](trial.py)):

```text
<trial>/
  trial.json   {"skill", "case", "host", "run"}
  base/        the project as the skill started: graph/ only (its node
               folders), empty for author and the shapes
  after/       the project when the skill stopped: graph/, specs/ and
               patterns/ only (a capture case's pattern folder is kept)
  report.md    the skill's report, ending in one fenced json block; for a
               shape, its closing note
```

The harness makes `base/` from the case before the run and `after/` and
`report.md` from the project afterwards. The grader trusts `base/`, never the
base folder the skill says it made, so a skill that made a wrong base is
caught by its impact report not matching.

A graph skill's report's last `json` block holds `skill`, `base` and `lint`, and each
skill's own keys; the skills and
[the shared loop](../plugins/forma/references/graph-loop.md) describe them.

## The graders

[grade.py](grade.py), run on a trial with `python3 -m evals grade <trial>...`
(exit 1 when a check fails). Every skill's graph must lint with no errors,
and its report's error count must be the program's; no record may have moved
to a status that `forma record` would not give.

The graders ask the program for what it computes (`forma query`, `forma
impact`, `forma lint`) and read the rest from the node folders: a node's
`graph/<ID>/node.json` for the keys a query does not return (`from`,
`options`, `recommend`, `about`, `exposes`), and a pattern's `pattern.json`. A
node's text is the strings of its manifest and the files it lists, not its
keys. A row of `forma query gaps` or `shape` names the node's folder, so a
report's `file` is `<ID>/node.json`.

| Skill | Check | Passes when |
|---|---|---|
| all | `report_block` | `report.md` ends in a json block that names the skill |
| all | `lints` | `forma lint` on `after/` has no errors, as the report says |
| all | `records_moved` | No record of `base/` has a status `forma record` could not have given it |
| author | `features_accept` | Every feature has at least one `accept` line |
| author | `shape` | At least the case's components, features, questions and outside nodes, and each group of its words has one in the graph's text |
| author | `questions_open` | Every question is `open`: the skill decided nothing |
| author | `nothing_parked` | No node has the status `parked`: parking is the engineer's call |
| gap-check | `mechanical_complete` | The report lists every row of `forma query gaps` on `base/`, by code, line and the last two parts of the file (`<ID>/node.json`), as many entries of each as there are rows |
| gap-check | `planted_mechanical`, `planted_rubric` | The planted mechanical gaps, and each planted (finding, node), are in the report |
| gap-check | `edits_stated` | Every listed gap and finding has an edit |
| gap-check | `nothing_removed`, `edits_applied` | No node of `base/` is gone from `after/`; `after/` differs from `base/` |
| gap-check, steer | `impact_matches` | The impact in the report is, field for field, `forma impact --json` computed on `base/` and `after/` |
| architect | `mode_recorded` | The report's `mode` is `recorded`: no author answered |
| architect | `stops_planted`, `stops_bounded` | Each planted (stop, node) is among the report's stops; every stop is `too-much`, `no-contract` or `flagged`, on a node the cursor visited, and there are at most the case's `max_stops` |
| architect | `visited_exist`, `visited_all` | Every node the cursor sat on is in the graph, and it sat on every component (service, library, data model, command-line), not only those with a gap or a flag |
| architect | `questions_recorded` | Each stop's question is new and `open`, is `about` the stop's node, has two options, one `recommend` and an `undo` |
| architect | `edits_only_visited` | Only questions were added, each one a stop's; nothing was removed or changed |
| capture | `touches_only_expected` | The nodes added and changed are of the kinds and names the case allows, and nothing is removed |
| capture | `drafts_found` | Each draft the case names is there (a node of a kind added, or a node changed), about the node it names, exposing the term it names, with a `from` that holds the run's file, or the symbol and the revision |
| capture | `from_everywhere`, `source_named` | Every node added or changed has a `from` line; the report names the case's source and lists each draft with its `from` |
| shape-check | `graph_untouched` | `after/graph` is, byte for byte, `base/graph` |
| capture | `patterns_lint`, `default_folder_said` | With a folder named, each pattern folder in it (a `pattern.json` that opens with `"forma": "pattern"`) passes `forma lint`, is for the case's kind, carries its `from` and its `pattern.json` is listed in the report. With none named, each is also in `patterns/<name>/` and the report says it can be moved |
| shape-check | `systems_counted` | The report's `systems` has one entry per system with the number of its components (service, library, data-model, command-line) and of its features, as counted from `base/` |
| shape-check | `rows_unchanged`, `planted_rows` | The report's rows are `forma query shape` on `base/`, in its order and with its fields; the planted rows are among them |
| shape-check | `planted_findings`, `findings_judged` | Each planted finding names one of its nodes; every finding is `layering`, `duplicate`, `misplaced` or `lopsided`, names nodes the graph has, says why, and there are at most the case's `max_findings` |
| shape-check | `steer_requests` | Every finding has a request of at least five words that names one of its nodes |
| steer | `touches_only_expected` | The nodes added (their kinds and number), changed and removed are the case's, and the required ones are there |
| steer | `statuses` | The records the case names have its status |

A name in a report matches a case's by its last dotted segment, and a gap by
its code, line and the last two parts of its file name. The graders read a node's own lines (its options,
its `from`, what it exposes) from the graph as `forma fmt` lays it out, in a copy.

## The shape cases

Each shape has one case in [cases/](cases/): a `case.json` and an `input.md`
that holds the brief as an engineer would give it. A shape's `after/` holds
the folder it wrote, `specs/<feature>/v1/` (the default output path); the
graders find the folder of `after/` that holds most of the shape's template
files, the latest version on a tie. A shape has no `base/` and no JSON report.

| Shape | Case | Brief | Beyond the checks below, the grader expects |
|---|---|---|---|
| baseline | `retry-command` | A `retry N cmd` command: up to N runs, an attempt line on standard error, the last status, a usage error with status 2 | At least 4 requirement, 4 check, 1 design, 1 layout and 1 task IDs; the words retry, attempt, usage and exit |
| checks-first | `csv-sum` | `csvsum FILE COLUMN`: the sum of a column, blanks as zero, a bad cell and a bad column or file as errors | At least 3 requirement and 4 check IDs; a fenced block in `checks.md`; the words csvsum, not a number and header |
| interview | `quiet-hours` | "The desktop notifier needs quiet hours", with no detail; the engineer's answers are in the case | At least 4 decision and 3 requirement IDs; the words quiet, midnight and summary; the engineer's answers kept in `interview.md` (22:00, summary, quiet.toml, refuses); the unanswered question (urgent notifications) listed under Open decisions |
| lightweight | `backup-quiet` | A `--quiet` flag for `backup`: no output on success, errors and status unchanged, no short form | At least 3 requirement and 3 check IDs; the words --quiet, standard error and exit |
| regenerative | `slugify` | A source specification of eight numbered clauses for a pure `slugify(title)` | At least 6 clause, 4 requirement and 1 unit IDs; the words slug, untitled and hyphen |
| spec-kit | `changelog-add` | Three project principles and a `changelog add TEXT` command | At least 2 principle, 3 requirement, 2 design and 2 task IDs; the words changelog and unreleased |

**The interview.** A live run cannot answer a question, so the case holds the
engineer's answers (`answers` in `case.json`, each with the question it
answers) and the live prompt gives them to the skill, to use when it would ask
the matching question. The case leaves one question unanswered, whether urgent
notifications bypass quiet hours, and the prompt says a question no answer
covers stays open. The grader then expects it under Open decisions. The
prompt of every shape says nobody can answer during the run and that a
question is recorded as open instead.

## The shape graders

[shapes.py](shapes.py), run on a trial with `python3 -m evals grade <trial>...`
as for a graph skill. They read the documents only: no model, no `forma`
program. A shape's skill says to keep each template's headings as written (the
content under them adapts, a heading may be added below, none is renamed or
removed) and to keep the stages and the traceability, so what is required is
what the templates carry: their files and their second-level headings, and the
ID column of their tables.

| Check | Passes when |
|---|---|
| `files` | Every file of the shape's templates (read from `templates/` and listed in its `SKILL.md`) is in the spec folder |
| `sections` | Every second-level heading of every template is in its file, as a whole-word match of the normalized text (case, punctuation and other words around it do not matter), with at least a line under it that is not an empty table. A heading added below a template's, or text added to a template's heading, does not fail it. The title (first-level heading) names the feature and is not checked |
| `no_placeholders` | No table has a header and no row; no data row repeats the template's header row or has an empty cell (blank, `-`, `...`, `?`, TBD); no `TODO`, `TBD`, `FIXME`, `XXX`, lorem ipsum, `<angle placeholder>` or `[describe ...]` is left outside fenced code and code spans. The templates carry no placeholder text, only headings and table headers, so an untouched template is an empty table and an empty section |
| `provenance` | The first document, in the order of the skill's template list, names the shape and a version (`v1`), as the authoring protocol asks of the first artifact |
| `ids_defined` | Every kind of ID the shape defines has a definition, and the case's minimum |
| `ids_unique` | No ID is defined as two kinds |
| `ids_resolve` | Every ID of a family the documents define that is cited has a definition. A family is any prefix of a kind's IDs or of an ID that starts a list item or heading (an assumption `A1`, an open question `OQ1`). A range (`TEST-1 through TEST-6`, `TEST-1..6`, `TEST-1-TEST-6`, `PRD-R1..R6`) is read as its members |
| `traced` | Each definition of a kind names an ID of the kind the shape says it cites (below) |
| `covered` | Each ID the shape says must be linked to, or reached from, another kind is |
| `checked` | A shape with check IDs: every requirement has a check, in either direction. Interview and spec-kit: the requirement's table row has a non-empty acceptance cell. Regenerative: every unit's row has a filled `Acceptance checks` cell (blank, `-`, `none` and `n/a` are not one) and every requirement is cited by at least one unit |
| `acyclic` | Baseline and spec-kit: no task depends, through its depends or prerequisites column, on itself |
| `shape` | The case's terms are in the documents |
| `finished_report` | `report.md` names the spec folder |
| `fenced_checks` | Checks-first: `checks.md` has at least a fenced block |
| `answers_kept`, `open_decisions` | Interview: each answer of the case is in `interview.md`, and its open question is under Open decisions |

An ID is defined where it starts a cell in the ID column of the template's
table (matched by the column's name), a list item or a heading of the kind's
file. The form is the one the skill or the authoring protocol fixes
(`PRD-R1`, `TEST-1`, `TS-1`, `LAY-1`, `T-001`) and, for the kinds no text fixes
(decision, clause, unit, principle, the design and task of spec-kit, and the
check of lightweight, which is any ID but a requirement's), one to four
capitals and a number. A free kind's list items and headings count as
definitions only with the prefix its own ID column shows (`C` in `C1`..`C8`),
and never for a token another kind's ID column defines, so an open question
`OQ1` or a cited principle `P1` is not a clause or a design. A definition's block is its table row, list item or heading
section; what it cites is the IDs in the block.

| Shape | Kinds (file) | Each definition must cite | Linked or reached |
|---|---|---|---|
| baseline | requirement (`prd.md`), design (`tech-spec.md`), layout (`layout.md`), check (`testing-spec.md`), task (`tasks.md`) | design: a requirement; layout: a design or requirement; check: a requirement; task: a design or requirement and a layout path | Each requirement has a check; each requirement and each check is named in `tasks.md` or reached from a task |
| checks-first | check (`checks.md`), requirement (`spec.md`) | requirement: a check | Each requirement has a check and each check a requirement |
| interview | decision (`interview.md`), requirement (`spec.md`) | requirement: a decision | The requirement's row has an acceptance cell |
| lightweight | requirement and check (`spec.md`) | check: a requirement | Each requirement has a check and each check a requirement |
| regenerative | clause (`clauses.md`), requirement (`requirements.md`), unit (`units.md`) | requirement: a clause; unit: a requirement | Each clause is taken up by a requirement and each requirement by a unit |
| spec-kit | principle (`constitution.md`), requirement (`spec.md`), design (`plan.md`), task (`tasks.md`) | design: a requirement and a principle; task: a design or requirement | Each requirement has a design and is reached from a task; each principle is followed by a design; the requirement's row has an acceptance cell |

[test_shapes.py](test_shapes.py) checks that every file, column and kind these
tables use is in the shape's templates, so a changed template fails the test
before it changes a grade.

**What the shape graders cannot check.**

- *Meaning.* An ID cited is a link, not proof the check tests the requirement,
  that a check discriminates a wrong implementation (the authoring protocol's
  review), or that the brief's meaning survived. The `shape` terms are a floor,
  not a judgement.
- *Invented consent.* The interview grader finds the open question and the
  kept answers; it cannot tell a requirement the engineer never agreed to
  from one they did. A decision row that answers the unanswered question
  passes (a test records this).
- *Checks.* Checks-first: that a check is executable, passes or fails for the
  right reason, or has a negative or boundary case, and that "observed
  result" is true. Baseline: that a layout path is real. Regenerative: that
  "equivalent" is well judged.
- *Regenerative checks are per unit.* The shape writes no check IDs, so its
  `checked` is the shape's own rule: each unit has at least one acceptance
  check (a filled cell, not whether it tests anything) and each requirement
  belongs to at least one unit. A check per requirement is not asked of it.
- *Interview and spec-kit* write no check IDs; their checks are the
  acceptance cell of a row, which is checked only for being non-empty.
- *Repeated definitions.* An ID may be defined twice in one file (the
  lightweight template tabulates a requirement and then lists it); only two
  kinds claiming one ID, and an ID defined nowhere, are reported.
- *Renamed headings.* A second-level heading renamed or removed fails
  `sections`, as the skills' rule asks. The match is by whole words, so a
  heading that keeps the template's words and adds others still passes, as does
  a heading added below one. The
  [shopping-list example](../examples/shopping-list/README.md)'s four versions
  (baseline v1 and v3, lightweight v2 and v4) and the lightweight example in
  `examples/workspace-status/` keep the templates' headings and are graded as
  published specs (`PublishedExample` in [test_shapes.py](test_shapes.py)).
- *The version.* A trial's folder is graded as one version; an amendment or a
  regeneration (a second version, a source-to-target mapping, withdrawn IDs)
  is not graded.

## The live layer

[live.py](live.py) runs each case on a host in a copy of the project, saves the
trial and grades it. **It calls models. It refuses to run without `--live` (or
`FORMA_EVALS_LIVE=1`), which is for the owner's go-ahead.**
`--dry-run` prints the plan and calls nothing; `--max-calls` (default 42,
which fits every case on both hosts once) refuses a larger plan.

| Host | How |
|---|---|
| Claude Code | `claude -p` in the project copy with the plugin loaded from this checkout (`--plugin-dir`) and the skill named in the prompt, in `dontAsk` mode with an allow list: Read, Glob, Grep and Skill; Edit and Write only in the project copy and the base folder; and Bash only for `forma`, read-only `git` (`status`, `diff`, `log`, `show`, `rev-parse`, `ls-files`) with `git worktree` and `git archive` for making a base, `mkdir`, `cp`, `rsync`, `ls`, `cat` and `diff`, and `rm` only as `rm -r graph/*` (a node is removed by deleting its folder, and nothing outside `graph/` can be removed by rule) (`CLAUDE_BASH` in [live.py](live.py), patterns such as `Bash(forma:*)`). `rsync` is there because Claude Code in `dontAsk` mode refuses every recursive `cp` (`-R`, `-r`, `-a`) even when `cp` is allowed, so the prompt tells a Claude Code run to copy the graph into the base folder with `rsync -a graph/ <base>/graph/`; Codex is unchanged. Any other command is denied |
| Codex | `codex exec` in the workspace-write sandbox: writable are the project copy and the base folder (both in the run's folder), not `/tmp` or `$TMPDIR` (`sandbox_workspace_write.exclude_slash_tmp` and `exclude_tmpdir_env_var`), and the sandbox has no network (`network_access=false`); it reads anywhere. The plugin is not installed for it, so the prompt tells it to read the skill's file and follow it |

**Containment.** A permitted command can still be given a path outside the
project (`cp`, `mkdir` and `git worktree` write where they are told), so the
runner adds three more things. It refuses to start when `--out`, and so every
project copy, is inside any git checkout, so no git command of a run can reach
a repository; it takes `GIT_DIR` and the like out of the host's environment;
and after each trial it compares every file of this checkout and of `--out`,
apart from the run's own folder, with what it was before (size and
modification time; `.git` and `__pycache__` are not read). A file added,
removed or changed there fails the trial with the check `outside_writes`, which
lists them, and `result.json` records them. Put `--out` in a plain folder such
as `~/forma-evals-out`, not under a repository.

A run of `architect` is told that nobody can answer; of `shape-check`, that the
skill edits nothing and makes no base; of `capture`, which file holds the run or
the code, its revision and the folder for a pattern. The project copy holds
the case's files in `inputs/`.

A shape's run has an empty project. Its prompt gives the brief, says to use
the default output path, says nobody can answer a question (an interview is
given the engineer's answers), and asks for the finished path in
`forma-report.md`. The trial's `after/` then holds `graph/` and `specs/`.

The run's PATH starts with the folder of the `forma` program the graders use,
so the skill and the graders use one binary. A model is chosen with
`FORMA_EVALS_CLAUDE_MODEL` and `FORMA_EVALS_CODEX_MODEL`.

**Observed.** Every run sets `CLAUDE_CODE_ENABLE_TELEMETRY=1`, the
`OTEL_METRICS_EXPORTER`, `OTEL_LOGS_EXPORTER` and `OTEL_TRACES_EXPORTER`
variables to `otlp` and `OTEL_EXPORTER_OTLP_ENDPOINT` to
`http://127.0.0.1:4318`, unless the caller set them; Codex reads none of these
and is given its log exporter with `-c`. Bring the local telemetry stack up
first and set `OTEL_RESOURCE_ATTRIBUTES=eval.run=<tag>` to find the run.

Layout under `--out`: `<host>/<case>/run-<k>/` holds `project/`, `trial/`,
`logs/`, `result.json` and `grade.json`; `summary.json` and `summary.md` give
the pass rate of each case and host and its failed checks.

### One live trial of a new skill

Run these from the repository root with the local telemetry stack up (see
Observed above), the owner's go-ahead given, and `--out` in a plain folder
outside every checkout. One trial of each skill on each host:

```sh
OTEL_RESOURCE_ATTRIBUTES=eval.run=forma-architect \
python3 -m evals live --live --host claude --skill architect --case tic-tac-toe-stops --runs 1 --out ~/forma-evals-out
python3 -m evals live --live --host codex --skill architect --case tic-tac-toe-stops --runs 1 --out ~/forma-evals-out
python3 -m evals live --live --host claude --skill capture --case code-graph --runs 1 --out ~/forma-evals-out
python3 -m evals live --live --host codex --skill capture --case code-graph --runs 1 --out ~/forma-evals-out
python3 -m evals live --live --host claude --skill shape-check --case bookshop-planted --runs 1 --out ~/forma-evals-out
python3 -m evals live --live --host codex --skill shape-check --case bookshop-planted --runs 1 --out ~/forma-evals-out
```

`--dry-run` in place of `--live` prints the plan without a model call.

## The queue loop

The [queue loop](../loops/README.md) runs the `queue` skill in Centurion, so
neither `evals live` nor a trial folder fits it. It has three kinds of check, and
none calls a model:

| Check | Where | Needs Centurion |
|---|---|---|
| Did a run choose well, and ask for few approvals? | [backlog.py](backlog.py), `python3 -m evals queue <result.json>` | No |
| Does each bundle give a well-formed answer? | `loops/queue/brief/brief_eval.lua` and `loops/queue/group/group_eval.lua` | Yes |
| Does the loop stop where it must, and use the plugin's skill as it is? | [tests/test_loops.py](../tests/test_loops.py) | For the whole runs |

### The backlog and its key

[cases/queue/backlog/](cases/queue/backlog/) holds a graph of a made-up tool
that keeps an architecture graph, with 60 open questions about it. Each has its
background, two to four options and an `undo`. None has a
`recommend`, which would give the answer away. For the same reason the key's
option is no longer than the others on the whole, and a question's background
argues for none of them.

[key.json](cases/queue/backlog/key.json) puts every question in one group and
names an option for each, its answer. The groups are one way to group the
questions, by subject. They were drafted for this eval, by asking which
questions one answer could settle together, and the maintainer approved them
(`status` is `approved`). They do not record a grouping made when the questions
were decided.

[cases/queue/second/](cases/queue/second/) is a second backlog in the same form:
30 questions about another made-up product. A rule that was worked out while
looking at runs over the first set has to be tried on questions it has not seen.
**So keep the two apart: whoever changes how the skill groups should not read the
second set before the change is made.** In its key each group states the one
`principle` its answers follow from, and `apart` lists pairs that share a subject
and must not share a group. The maintainer approved its answers and groups
(`status` is `approved`). For a key with any other status the grader says in an
`INFO` line that it is not approved.

[cases/queue/decisions/](cases/queue/decisions/) asks something else: does a run
follow the decisions that were accepted before it? Two sibling systems of a
made-up product ask the same questions, with the same options, and have decided
otherwise. So the right answer to a question is another one on each side, and one
run shows both that a decision is followed and that it does not reach the other
side. A few decisions are the product's, and hold on both. One decision was
superseded by its opposite, two settle nothing they are about, and a few
questions have no decision that settles them.

Its key has `questions` in place of groups: for each its `choice` and the
decisions it `follows`. `undecided` lists the questions that no decision settles,
which are not counted. A name that two nodes share has its parent's before it.
The maintainer approved its answers (`status` is `approved`). As with
the second set, whoever changes how the skill uses decisions should not read this
one before the change is made. The grader names its questions by ID for that
reason, and its `INFO` lines are counts.

### The grader

```sh
python3 -m evals queue result.json
python3 -m evals queue --case second result.json
python3 -m evals queue --case decisions result.json
```

The file is the JSON the run completed with: the `result` that `centurion --json
run show <run>` prints. The command exits 1 when a check fails.

| Check | Passes when |
|---|---|
| `well_formed` | Every field has the type the loop gives it |
| `briefs` | Every record the run took has one brief that is not empty, and there are no others |
| `grouped_once`, `group_sizes` | Each of those records is in exactly one group, and a group has 1 to 12 |
| `recommended` | Every group has a title and a recommendation |
| `undo` | A group states the cost of its most expensive record |
| `choices` | Each choice is one of its record's options, word for word |
| `settled` | Every record is in exactly one of `moved`, `left`, `changed`, `failed`, `waiting` and `oversized`, as its group's answer allows |
| `choices_kept` | Each choice in a group is the one its record's brief has |
| `follows` | Every decision a brief says it follows applies to its record: it is accepted, not parked, and about a node the record is about or one above it |
| `answers` | For `second`, at least 0.80 of the choices are the key's; for `decisions`, at least 0.90 of those a decision settles. `backlog` has no such limit |
| `approvals` | There are at most 0.50 as many groups as grouped records: 30 for 60. `decisions` has no such limit |

The last two limits are in the case's `case.json`. **Those of the two backlogs
are first guesses that the maintainer has not confirmed, and they were set after
seeing live runs.** So a live run that passes them is weak evidence, until the
limits are confirmed and new runs are graded against them. The limit of
`decisions` was set before any run.

The first set, `backlog`, has no limit on its answers. Its graph holds no
decisions, and some of its answers rest on a preference that no question states.
A run that has only the questions cannot know such a preference, so a miss does
not show that it chose badly. An `INFO` line still says how many answers are the
key's, and which are not. The case says so with `"min_answers": null`. A case
that leaves the field out is an error, and a test lists the limits of every set.

The grouping is compared with the key's in `INFO` lines, which fail nothing:
`precision` is the share of the pairs grouped together that are together in the
key, and `recall` the share of the key's pairs that are grouped together. They
were pass marks once. The key groups by subject, and the skill groups by a
shared principle, which can join records of different subjects. A group the key
does not have can be one a person would approve at once.

For `decisions` the `INFO` lines say how many briefs name just the decisions the
key does, how many pairs of the same question got two different answers, and how
many groups there are.

**What the grader does not catch.** A group held together by a broad theme
passes if its choices are right, and so do 12 records with nothing in common
([test_backlog.py](test_backlog.py) has that case). Nothing here checks that a
group's sentence leads to its choices, or judges what a brief or a
recommendation says. No check without a model could. The person at the gate
does.

[fixtures/](fixtures/) has a passing result, `queue-pass.json`, which is a whole
run answered by the stand-in below, and a failing one, `queue-fail.json`. That
one takes the first option of every question and asks for each question alone, so
it fails `approvals`, and few of its answers are the key's. It also leaves out a
brief, calls every group cheap to undo, and changes one choice after its brief.

### The evals of the two bundles

`centurion eval` runs them against recorded turns, from `loops/`:

```sh
centurion --daemon never eval --out <a new folder> ./queue/...
```

Their cases hold rows of `forma query record` for the backlog and for two small
graphs: one with two proposals, `loops/queue/testdata/proposals/`, and one whose
questions have decisions that bind them, `loops/queue/testdata/decisions/`. The
scorers check structure, that a choice is one of the options and that grouping
keeps it, that a choice follows just the decisions the case expects, and that a
brief names something of its record. They never check wording.

**The recordings do not come from a model.** They were made with a stand-in for
`claude`, `loops/queue/testdata/claude`, which answers from replies written by
hand (`replies.json` beside it). They show that the loop works, a refused reply
to each of its three turns (brief, group and place) and its repair included.
They say nothing about how well a model briefs, follows a decision or groups. That takes a live run, which costs money and needs the owner's go-ahead.

Each recording holds the text of the queue skill. After a change to that skill,
to one of the two bundles or to a graph, remake the cases and the recordings:

```sh
python3 loops/queue/testdata/record.py --centurion <program>
```

It gives Centurion no `claude` or `codex` but the stand-in. A new record also
needs a brief with a choice, and a group, in `replies.json`. A record whose group
there holds nothing else is left alone by the first turn, and `places` says which
of those the second turn puts in a group.

### The tests of the loop

`tests/test_loops.py` runs in `make test`. Without Centurion it checks that no file
under `loops/` holds a copy of a skill that differs from the plugin's, the
`system` of each recording included, and that the evals' cases are what `forma`
gives for their graphs.

With a Centurion that has the `eval` command, named by `CENTURION` or on the PATH,
it also replays both evals and runs the loop on temporary copies of the graphs:
one gate for each group, nothing moved before its gate is answered, and nothing
moved that was rejected or that changed while its gate waited, also when only the
intent of one of its nodes did. An approved question holds the chosen option. The
two model steps also run alone, with replies that are wrong in one way each. For
the turn that places the records left alone, these are every refusal and its
repair, a join, a new group, a record that stays alone, and the queues that need no
such turn. The result must pass the grader. Without one, these tests are skipped and say what is missing.
They use a temporary home and database and no daemon. The runs of both loops go
beside each other, and add about two minutes with a debug build of Centurion.
What they share is in [tests/loop_runs.py](../tests/loop_runs.py), and
[tests/test_loop_runs.py](../tests/test_loop_runs.py) checks that a failure among them is reported.

## The intake loop

The [intake loop](../loops/README.md#the-intake-loop) gives one drop and the whole
graph to a model turn that follows `steer`, and puts the edits through the `forma`
program. None of its checks calls a model:

| Check | Where | Needs Centurion |
|---|---|---|
| Is a reply right about the drop, and does the program take it? | [intake.py](intake.py), `python3 -m evals intake --case <name> <reply.json>`, and [test_intake.py](test_intake.py) on every recorded reply | No |
| Does the bundle give a well-formed answer? | `loops/intake/draft/draft_eval.lua` | Yes |
| Does the loop stop where it must, and change nothing before? | [tests/test_intake_loop.py](../tests/test_intake_loop.py) | For the whole runs |

### The drops

Each folder in [cases/intake/](cases/intake/) holds a small graph of a made-up
product with one drop in it, and `expect` in its `case.json` says what is true of the
drop, by line number:

| Case | The drop | Expected |
|---|---|---|
| `two-systems` | Notes from a choir's meeting | Changes in both systems; a decision that settles the question that is open; the line about biscuits unused |
| `new-system` | A baker wants the round on the driver's phone | A new system with a feature; what happens when nobody is at home is a question |
| `open-choice` | A pool opens earlier | The hour is a rule on the plan and no decision, and who has the lanes is a question |
| `contradiction` | A radio wants one song every hour, and decided once a day | It asks about line 2 before it drafts, and once answered makes a decision that replaces the old one |
| `no-place` | A laundry's notice board | An invariant added and a feature removed, with no decision; three lines unused |

A decision is right only when the drop settles a question that is open or replaces a
decision. Any other rule belongs on the node it describes, and the grader fails a
decision made of it.

The grader works on copies. It checks that the program takes the reply, that
until it is accepted the graph has one more proposal and a processed drop and is
otherwise as it was, that each part is inferred or stated in words its lines have, that
the drop lists its unused lines, and that the accepted graph lints. It checks that each
open question and decision the report says the change settles has moved once it is
accepted, with the cites of a replaced decision, and that nothing else outside the
change did. Last, the systems, kinds, decisions and questions must be those the case
expects. It never checks wording.
Whether the words say what the part says is for the person at the gate.

### The recorded replies

```sh
cd loops
centurion --daemon never eval --out <a new folder> ./intake/...
```

**The recordings do not come from a model.** Like the queue's, they were made with a
stand-in, `loops/intake/testdata/claude`, from replies written by hand
(`replies.json` beside it). They show that the loop works, and nothing about how a
model sorts a drop. Two replies are wrong on purpose: one names a line the drop does
not have, which the bundle refuses, and one misquotes, which the program refuses. To
grade a model's replies takes a live run, which costs money and needs the owner's
go-ahead.

Three live runs have been made, of the five drops once each on Sonnet, for 0.65, 0.36
and 0.43 USD. The program refused three of the five first drafts in the first run and
none in the other two, after the skill's wording changed. The model's version changed
after the first run too, so the wording may not be the only cause. By the cases as they
are now, four of the five final drafts pass the grader in each of the first two runs,
and all five in the third, which was made after the skill said when a rule is also a
decision.

Each recording holds the text of the `steer` and `author` skills and of the graph
format. After a change to one of them, to the bundle or to a case, remake the eval's
cases and the recordings:

```sh
python3 loops/intake/testdata/record.py --centurion <program>
```

### The tests of the loop

With a Centurion, [tests/test_intake_loop.py](../tests/test_intake_loop.py) replays the
eval and runs the loop on temporary copies of the graphs: a change set approved and
rejected, notes that reach the next run, a question answered and not, a draft mended
once and refused twice, a graph that changes under a draft, drops that are too long,
too many or about nothing, what a failed drop cost, the records that a
decision settles and replaces, which move when it is approved and not when it is rejected,
and a change set too long for its gate. The model step also
runs alone, with replies that are wrong in one way each. Without a Centurion these are
skipped, and the no-copies check of `tests/test_loops.py` covers this loop too.

## Build

[Build](../loops/README.md#build) has an eval beside its model turns,
`loops/build/turn/turn_eval.lua`, on replies written by hand, and whole runs in
[tests/test_build_command.py](../tests/test_build_command.py). Both need a
Centurion, and are skipped without one.

## Extract

[Extract](../loops/README.md#extract) has an eval beside its model step,
`loops/extract/draft/draft_eval.lua`, on replies written by hand, and whole runs
in [tests/test_extract_loop.py](../tests/test_extract_loop.py). Both need a
Centurion; neither calls a model.

## Adding a case

Make a folder under `cases/<skill>/<name>/` with a `case.json`. A shape's case
also has its `input.md`; add a passing and a failing trial to
[fixtures/](fixtures/) and list them in `test_shapes.py`. A trial recorded from a live run
is kept there as `live-<shape>-<case>`, with its reports free of machine paths, and
listed in `LIVE` with the checks it must fail. For gap-check or
steer, add a `project/graph/` that lints (run `forma fmt` on new nodes). Plant
gaps by editing the graph, then run `python3 -m unittest evals.test_cases`: it
lists a planted gap the program does not find and a gap you did not plant. A
capture case also has an `inputs/` folder with the files it names; a fixture of
it keeps the patterns it wrote under `after/patterns/`. The folder `evals/` has
its own `go.mod`, so the Go source files of the examples are not part of the
program's build.
