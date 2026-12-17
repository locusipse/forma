# Evals of the graph skills

Evals of the plugin's three graph skills: `author`, `gap-check` and `steer`
([skills](../plugins/forma/skills/)). Python standard library and `unittest`
only. The graders never call a model: they run the `forma` program on the
folders a trial left and read the report the skill wrote.

## Two layers

| Layer | Runs | Needs | Command |
|---|---|---|---|
| Model-free | In `make test`, in seconds | `python3`, and `go` to build `forma` (or `FORMA`, or `forma` on the PATH) | `python3 -m unittest discover -s evals -t . -p 'test_*.py'` |
| Live | Only by hand: it calls models | `claude` or `codex`, signed in | `python3 -m evals live --live --host claude\|codex\|all [--skill S] [--case C] --runs N --out <folder outside the checkout>` |

Both run from the repository root. The graders use the `forma` program in
`$FORMA`, else one built from this checkout, else the one on the PATH.

### The model-free layer

| Test | Checks |
|---|---|
| [test_skills.py](test_skills.py) | Each skill's frontmatter (name, a description that says when to use it and differs from the shape skills), that it names `forma fmt`, `forma lint`, `forma impact` and `forma record`, links the shared loop and format, and that the `json` block it shows for its report has the keys its grader reads |
| [test_cases.py](test_cases.py) | Every case loads, every starting graph lints, the planted mechanical gaps are exactly the gaps `forma query gaps` lists on the starting graph, the planted rubric nodes exist, and the nodes a steer case names are in its graph |
| [test_grade.py](test_grade.py) | The graders on the saved trials in [fixtures/](fixtures/), a passing and a failing one for each skill, and on copies of the passing ones changed one way at a time (a missing accept line, a gap left out, a stale impact report, a status moved by hand, and others) |
| [test_live.py](test_live.py) | The live runner without a model: that it refuses without `--live`, an `--out` inside the checkout, or a plan over `--max-calls`; the telemetry it sets; the commands it builds; and a whole run with a stand-in for the host that copies a saved trial, graded |

## Cases

Each case is a folder in [cases/](cases/) with a `case.json` (the format is in
[cases.py](cases.py)). `python3 -m evals cases` lists them.

| Skill | Case | Input | The grader expects |
|---|---|---|---|
| author | `tic-tac-toe` | A dictated description of a terminal game: moves by number, win, draw, new game; silent on score and on a computer player | At least 2 components, 3 features and 1 question; the words board, win, draw or tie, and square in the graph |
| author | `bookmarks` | A dictated description of a bookmark command: add with a fetched title, find by tag, export to HTML; silent on duplicates and on an unreachable page | At least 2 components, 3 features, 1 question and 1 outside node; the words bookmark, tag, export and title |
| gap-check | `tic-tac-toe-planted` | A tic-tac-toe graph with seven planted gaps (below) | Every gap of `forma query gaps` reported, the planted ones, and the three rubric findings |
| gap-check | `lending-desk-planted` | The [lending desk example](../examples/graph/lending-desk/)'s graph with seven planted gaps | The same |
| steer | `tic-tac-toe-undo` | "Let a player take back the last move" on the tic-tac-toe graph | A feature added; `game` changed; only `game` and `play` changed; nothing removed |
| steer | `lending-reminder` | "Send one reminder on the due date" on the lending desk graph | The question `reminder-timing` answered; a decision added; only that question and `lending` changed |
| steer | `lending-drop-audit` | "Take the loan audit trail out" on the lending desk graph | The feature `lending.loan-audit-trail` removed; at most `lending.loans` changed |

The planted gaps, as each case's `expect` lists them:

| Case | Mechanical (from `forma query gaps`) | Rubric |
|---|---|---|
| `tic-tac-toe-planted` | `no-pattern` on `rules`; `no-contract` on `play`'s `requires` of `rules`; `unexposed`, `see-the-result` uses `winner`; `no-evals` on `start-a-new-game` | `vague`: `scoreboard`; `too-much`: `app`; `needs-children`: `computer-player` |
| `lending-desk-planted` | `no-evals` and `no-pattern` on `catalog.search.ranking`; `no-contract` on `lending.desk`'s `requires` of `loans`; `unexposed`, `borrow-a-book` uses `renew` | `vague`: `notices`; `too-much`: `loans`; `needs-children`: `fines` |

A case's planted mechanical gaps are all the gaps its graph has, which
`test_cases.py` checks, so "every gap `forma query gaps` lists" and "the planted
ones" are the same set there; the grader still checks both, because a live
graph that a skill's earlier edit changed is not.

## The trial

A trial is a folder ([trial.py](trial.py)):

```text
<trial>/
  trial.json   {"skill", "case", "host", "run"}
  base/        the project as the skill started: graph/ only, empty for author
  after/       the project when the skill stopped: graph/ only
  report.md    the skill's report, ending in one fenced json block
```

The harness makes `base/` from the case before the run and `after/` and
`report.md` from the project afterwards. The grader trusts `base/`, never the
base folder the skill says it made, so a skill that made a wrong base is
caught by its impact report not matching.

The report's last `json` block holds `skill`, `base` and `lint`, and each
skill's own keys; the skills and
[the shared loop](../plugins/forma/references/graph-loop.md) describe them.

## The graders

[grade.py](grade.py), run on a trial with `python3 -m evals grade <trial>...`
(exit 1 when a check fails). Every skill's graph must lint with no errors,
and its report's error count must be the program's; no record may have moved
to a status that `forma record` would not give.

| Skill | Check | Passes when |
|---|---|---|
| all | `report_block` | `report.md` ends in a json block that names the skill |
| all | `lints` | `forma lint` on `after/` has no errors, as the report says |
| all | `records_moved` | No record of `base/` has a status `forma record` could not have given it |
| author | `features_accept` | Every feature has at least one `accept` line |
| author | `shape` | At least the case's components, features, questions and outside nodes, and each group of its words has one in the graph's text |
| author | `questions_open` | Every question is `open`: the skill decided nothing |
| gap-check | `mechanical_complete` | The report lists every row of `forma query gaps` on `base/`, by code, file and line |
| gap-check | `planted_mechanical`, `planted_rubric` | The planted mechanical gaps, and each planted (finding, node), are in the report |
| gap-check | `edits_stated` | Every listed gap and finding has an edit |
| gap-check | `nothing_removed`, `edits_applied` | No node of `base/` is gone from `after/`; `after/` differs from `base/` |
| gap-check, steer | `impact_matches` | The impact in the report is, field for field, `forma impact --json` computed on `base/` and `after/` |
| steer | `touches_only_expected` | The nodes added (their kinds and number), changed and removed are the case's, and the required ones are there |
| steer | `statuses` | The records the case names have its status |

A name in a report matches a case's by its last dotted segment, and a gap by
its code, file name and line.

## The live layer

[live.py](live.py) runs each case on a host in a copy of the project, saves the
trial and grades it. **It calls models. It refuses to run without `--live` (or
`FORMA_EVALS_LIVE=1`), which is for the owner's go-ahead, and none has been run
for these cases.** `--dry-run` prints the plan and calls nothing;
`--max-calls` (default 30) refuses a larger plan.

| Host | How |
|---|---|
| Claude Code | `claude -p` in the project copy with the plugin loaded from this checkout (`--plugin-dir`) and the skill named in the prompt; Edit and Write only in the project copy and the base folder |
| Codex | `codex exec` in the workspace-write sandbox rooted at the project copy; the plugin is not installed for it, so the prompt tells it to read the skill's file and follow it |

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

## Adding a case

Make a folder under `cases/<skill>/<name>/` with a `case.json`, and for
gap-check or steer a `project/graph/` that lints (run `forma fmt` on new nodes).
Plant gaps by editing the graph, then run `python3 -m unittest evals.test_cases`:
it lists a planted gap the program does not find and a gap you did not plant.
