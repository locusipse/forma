# Loops

This page describes `main`. Forma 0.3.0 has no `forma queue`, its `forma intake`
starts no run, and its `forma extract` runs on Centurion 0.4.0. On `main` all
three need a Centurion newer than 0.4.0, which is not released yet: build it
from Centurion's `main`.

A loop drives the plugin's skills when no author is at the prompt. It is a
workflow file for [Centurion](https://github.com/locusipse/centurion), which
runs it: Forma runs no workflow, and the `forma` program and the plugin need
no Centurion. There are three: the [queue](#the-queue-loop) prepares open questions
for a decision, [intake](#the-intake-loop) works what you drop into the graph,
and [extract](#extract) draws a graph from existing code. None of them builds
code: see [building from a design](../docs/guides/graph.md#building-from-a-design).

Three further [workflows work on projects](#workflows-over-projects) and their
links.

Centurion loads all of them from a folder that `forma` writes
([the first start](#the-first-start)), and `forma queue`, `forma intake` and
`forma extract` start them.

## The queue loop

It takes the open questions and proposals of a project's `graph/` and prepares
them for one person to decide:

1. It reads the queue with `forma query record`.
2. It writes a brief for each record and chooses one of its options, up to eight
   records to a model turn. The accepted decisions about a node the record is
   about, or about a node above one, come first: where one leads to an option,
   the loop chooses it and names the decision.
3. It groups the records that one principle answers, each group
   with a recommendation and what it costs to undo. A second turn takes the
   records left alone and puts each where a group's principle answers it, or
   leaves it alone.
4. It stops at one gate for each group, one after another. The gate shows the
   recommendation, and each record with its brief, its recommended option and
   the decisions that option follows.
5. When you approve a group, `forma record` moves each of its records: a
   question to `answered`, with the option chosen, a proposal to `accepted` or
   `rejected`. When you
   reject it, its records stay open.

In a [Forma project folder](../docs/guides/projects.md) each move is a commit,
under your git name and email, which `forma queue` reads when you start the run,
and the specs that the answers changed are written and committed at the end
(`forma spec --commit`). A move that was cut off, or that ended before its commit,
is asked for again, and what is left is committed. A move that `forma` refuses,
for example while a merge is in progress, is named at the end with the `forma
record --commit` command that gives the answer you approved, without a new queue.

The loop decides nothing. No record changes status before the gate of its
group is approved. A record is not moved if it, the intent of a node it is about
or a decision that binds it changed after it was briefed: `forma record --if-hash` checks that and
moves the record in one command. A
record that `forma` could not move is reported, and the run goes on. A
proposal that holds a change set is left out: it is judged by its own difference,
with `forma record`.

An answered question holds the option chosen in its `answer`. Generated specs do
not show it: a choice a builder must follow needs a decision record.

### The files

| Path | What it is |
|---|---|
| [queue/queue/](queue/queue/) | The conductor: reads the queue, starts the other two, asks at the gates and moves the records |
| [queue/brief/](queue/brief/) | Writes the briefs of one batch and chooses an option for each record, in one model turn |
| [queue/group/](queue/group/) | Groups the briefed records without changing a choice, in one model turn, and places the records left alone in a second |

The conductor reads the plugin's
[queue skill](../plugins/forma/skills/queue/SKILL.md) from the `forma` program
when the run starts (`forma skill show queue`) and gives it to `brief` and
`group`, which send it to the model as it is. There is no copy of a skill in
this folder apart from what the evals' cases and recordings hold, and a test
fails if one of those differs. The question the loop stops on, and that it
needs an approval, come from the skill's
[questions.json](../plugins/forma/skills/queue/questions.json).

Lua checks each reply and never repairs it: every record is in exactly one
group, a choice is one of the record's options word for word, a decision it
follows is one that binds the record, and what a group
costs to undo is worked out from its records. A reply that fails gets one more
turn, told what was wrong. A second failure of the same turn ends the run before any gate.

### Run it

You need a Centurion newer than 0.4.0 that lists what a run may be granted
(`centurion grant list`), the `forma` program and Claude Code signed in.

```sh
forma queue                          # the graph of the current directory
forma queue --project <name, ID or folder>
```

The run calls a model: at most 1 USD for each turn that writes briefs and 2 USD
for each that groups. Starting, coming back, the gates, `--run`, `--stop` and
the exit codes are [as for extract](#extract). Without `--project` it is the
graph of the current directory, else that of the project that claims the
repository.

Each gate is read in full on the screen before it can be approved, and can also
be answered with `centurion gate`:

```sh
centurion gate list <run>
centurion gate approve <run>
centurion gate reject <run> --reason "..."
```

A run started by hand takes the folder and the program as input, and a day with
`centurion delivery start`, not `run start`, which counts the time spent at a
gate against a shorter deadline:

```sh
centurion delivery start forma/queue --input '{"project": "<folder>", "forma": "<program>"}'
```
A run started like this, with no `git` in its input, commits nothing.


### Limits

- One model turn groups the whole queue, so a run takes the oldest records that
  fit in it, between 100 and 200 of ordinary length, and lists the rest as `waiting`. A
  group has at most 12. A record too long for one turn or one gate with its decisions is left
  out and listed as `oversized`.
- Nothing checks that a choice obeys the decision it names, or that a decision it
  ignored did not apply. The gate shows the names for you to judge.
- A run waits for a day at most. The groups you have not answered by then are
  lost with their briefs, and their records stay open.
- The gates come one at a time, and an answer is approve or reject. To take
  another option for one record, reject the group and move the record yourself.
- `bundle.json` lists each gate with its kind, and a rehearsal compares it with
  what the script opens. A gate's name, `approval-1` and so on, says which it is.

### Its evals

`brief` and `group` have an eval beside them, run by `centurion eval` against
recorded replies. [The evals guide](../evals/README.md) says what is checked, how the
recordings were made and what they do not show.

## Workflows over projects

Three more workflows work on projects and the links between them, and are
started by [the commands](../docs/guides/projects.md#workflows-over-projects)
`forma repair`, `forma catch-up` and `forma project onboard`:

| Workflow | Child | What the child's one model turn does |
|---|---|---|
| [repair](repair/repair/) | [repair-propose](repair/propose/) | Says what replaces an item that is no longer exposed |
| [catch-up](catch-up/catch-up/) | [catch-up-draft](catch-up/draft/) | Drafts the fixes for what changed |
| [onboard](onboard/onboard/) | [onboard-propose](onboard/propose/) | Proposes which repositories form a project |

The children have no tool. Everything that is read, checked or written is a
step of the `forma` program (`forma work-step`), which the parent runs in
`work/` of Forma's home and stops after five minutes. A catch-up leaves a file
there for each project, `catch-up-<project ID>.json`: the request it applied
last, by which a step that is run again is answered. The next one writes over
it. A turn costs at
most 1 USD, and there are at most three of each kind.

Each child has an eval beside it. **Its recordings are not a model's**: they were
made from replies written by hand and show the shape of a turn only.

```sh
centurion --daemon never eval --out <a new folder> ./repair/... ./catch-up/... ./onboard/...
```

## The intake loop

It takes the new drops of a project's inbox (`forma drop`), oldest first, and
makes one change set of each for you to accept or send back:

1. It reads the drop and the graph with `forma intake`.
2. One model turn drafts edits by the [steer skill](../plugins/forma/skills/steer/SKILL.md),
   with the author skill for a new system. It says which words of the drop state
   each part.
3. When the drop contradicts the graph or itself, or needs a parked node, it
   stops at a question gate (`question-1` and so on) and drafts again with your
   answer.
4. `forma propose --edits` makes the edits in a copy, lints it, checks the
   words, marks each part stated or inferred and adds the result to the graph as
   an open proposal. What it refuses goes back to the model once.
5. It stops at an approval gate (`approval-1` and so on). The gate shows what the
   change costs to undo, a line for each node it touches, then its checks (accept
   lines, invariants and promises), the lines it did not use, what was inferred and
   what was stated, with the words, and the command that shows the whole difference
   from any folder. A check the drop does not say is marked `[inferred]`. A node it
   adds with no check is named. Each gate of intake says what the run has spent.
6. Approved, `forma record` applies the whole change. Rejected, nothing is
   applied, your reason is kept on the proposal and the drop is `new` again: the
   next run reads the reason.

When it ends, and when a queue ends, the command says what is open in the graph,
as `forma green` finds it, with the command that closes each thing: `forma
queue` for the open questions, `forma spec` (in a project folder, `forma spec
--commit`) for specs that are missing or stale.
No command closes a mechanical gap: `forma green` lists them and the gap-check
skill proposes edits. The nodes with no check are named. Then it says where the design is.

In a [Forma project folder](../docs/guides/projects.md) step 6 also commits the
change, under your git name and email. A step has an empty home, so they are
read when you start the run, by `forma intake`. The step that runs `git` takes
`PATH` and `TMPDIR` from Centurion's daemon. At the end the run writes the specs
that are missing or stale and commits them (`forma spec --commit`); one that
holds what you wrote is left and named. A run in a project folder that could
not commit, with no `git` on that `PATH` or no identity in its input, ends with
`cannot_commit` before any model turn. A graph beside its code needs neither.

Only your name and email go to the run, not your global ignore file. The commit
holds the files of the change and of the proposal, whatever an ignore file says
of them, and no other file, so a `.DS_Store` is left where it is. **An edit of
your own that you had not committed, in a file the change also touches, goes into
that commit**: look with `git show`, or commit your edits before you approve. The
drop's `processed` status is committed with the accepted change, where that is
all that changed in the drop's manifest. A change set you send back is committed
too, as `rejected`, with your reason.

A file that the graph does not allow, such as an unlisted file in a node's
folder, stops the loop however git sees it: the run or the change set names it.
Remove it, then run the loop again, or `forma record <proposal> accepted` for a
change you have approved. A change that no longer fits the graph stays open:
mend that, or `forma record <proposal> rejected`, and the drop can be drafted
again.

While a merge, a cherry-pick or a revert is in progress, an approved change is
not applied: the change set stays `open`, with what to do. When git fails after
you approve, for example on a lock file, the change set reads `applied_not_committed` with an `error`, and the
result's `not_committed` lists it: the change is in your graph and no commit
holds it. Mend what git says, then run `forma record <proposal> accepted`, which
commits what is left.

Before you approve, it writes two things to your graph: the open proposal, and
the drop's status with its unused lines. The copy is a temporary folder of the
`forma` program and is gone when the command ends.

| Path | What it is |
|---|---|
| [intake/intake/](intake/intake/) | The conductor: reads the inbox, runs `forma`, asks at the gates |
| [intake/draft/](intake/draft/) | Drafts the edits of one drop, in one model turn and at most one repair |

```sh
forma drop notes.md
forma intake                                           # or: --project <name, ID or folder>
centurion gate approve <run> --note "<your answer>"    # a question gate
centurion gate approve <run>                           # a change set
centurion gate reject <run> --reason "..."
```

In a folder that is to become a project,
[`forma project start`](../docs/guides/projects.md#a-project-from-a-prompt) makes
the project, drops a prompt and starts this loop, in one command.

`forma intake` with a drop prints that drop, as before; with none it starts the
loop, or comes back to the active one. A run costs at most `--max-cost` USD (10
unless given; 0.05 to 50), and each model turn at most 2 USD. A drop takes one or
two turns, and up to eight when the model asks questions and its drafts are
refused. A drop the limit no longer covers is left, and said so. When a turn
gives nothing, as when the model's program is not signed in, the command says so
and exits 1; a turn that reports no cost counts its whole budget for the limit,
and the cost is shown as unknown and at most that. Repair, catch-up and
onboarding do the same. To start the
run by hand, give `centurion delivery start forma/intake` the input that
`forma intake --start-input [dir]` prints.

What to know:

- A run takes 10 drops and lists the rest as `waiting`. The drop and the whole
  graph must fit one turn, about 150 KB, or the drop is `oversized`.
- Drops are worked one after another, each against the graph the last left. A
  gate that is not answered holds the rest.
- While the loop applies and commits, do not run a `forma` command that writes
  in the same project folder: a step does not take the lock of your Forma home.
- A proposal outlives its run. When a run ended before you answered, accept or
  reject it with `forma record`.
- `stated` means that the words are in the drop. Whether they say what the part
  says is yours to judge, which is why the gate shows both.
- A drop with nothing for the graph stays `new`. Put it away with `forma record
  <drop> set-aside`.
- A long change set does not fit a gate. The gate says how much it left out and
  names the command that shows the whole.
- When a decision in the change set settles an open question or replaces a
  decision, the gate names it. Approving also marks that question `answered` or that
  decision `superseded`.

## The first start

Centurion grants a run only the folders and programs its `config.toml` lists.
`forma` never edits that file. Two things are needed, both in Centurion's home:

1. The folder of workflows. The first time, `forma` prints these lines to add:

   ```toml
   [workflow_folder."forma"]
   path = "/home/you/.forma/workflows"
   ```

2. What a run may be granted. A run that needs a folder or program which is not
   listed for its workflow waits and asks, on the screen or with
   `centurion gate approve`, naming the workflow and everything missing.
   Approved, it is listed for that workflow.

An approval holds for one workflow exactly as it was approved, with those it
starts: `forma/queue` with `forma/queue-brief` and `forma/queue-group`, and so
on. A start of the same workflow, unchanged, does not ask again for what is
listed. A workflow that changed, or one of those it starts, asks again under its
new version; a changed workflow under the version that is installed is refused.
Forma makes the version from what the files hold, so an update of them asks, and
a file edited by hand, with its version left, is refused once that version is
installed. An approval of one workflow holds for no other. `centurion grant list` shows what is
listed and `centurion grant remove <label>` takes one back.

Queue and intake are installed once for all projects. A run is told the graph's
folder and the `forma` program, and is granted those two, so each workflow asks
once for each new project folder. A listed folder covers what is under it, for
the workflow it was approved for: after a first `forma extract`, which asks for
Forma's home, queue still asks for a project's folder under it. A run is granted
its own project's folder only.

This fixes which program runs and where it starts. It does not stop that program
from reading or changing files elsewhere.

The grant names the program by its file, so a `forma` at a new path is asked
about again. An installer that keeps a launcher at a fixed path sets
`FORMA_LAUNCHER` to it, a file named `forma` that can be run and answers
`--version` as `forma` does: the grants then name the launcher. An update of
`forma` then asks again only for the workflows it changed. Extract's holds the
paths of the program and of Forma's home, so another path changes it too.

Queue and intake need a Centurion with this list; an older one is named before
anything is installed or started.

### From an earlier install

`loops/install.py`, which is gone, put `forma-queue` and `forma-intake` into
Centurion's database. Their runs stay there, and `forma queue` and
`forma intake` do not join them. Before the first `forma queue` or
`forma intake`, answer or cancel such a run: `centurion run list` shows it,
`centurion gate list <run>` what it asks, and `centurion run cancel <run>` stops
it. A start on a folder that such a run still works names the run when it can
read it from Centurion within a few seconds. At a terminal it then asks before
it starts: Enter starts a new run, `n` starts nothing. Without a terminal it
starts. It cannot name the run of an install whose bundles have no manifest of
the current form.

## Manifests and rehearsals

Each bundle's `bundle.json` says what its workflow is for, what it needs, the
steps and gates it may take, the bundles it starts and what its result holds, in
Centurion's
[manifest form](https://github.com/locusipse/centurion/blob/main/docs/guides/bundle-manifest.md).
`rehearsal.json` beside it walks the workflow to each of its ends with no model
or program:

```sh
forma workflows
cp loops/queue/queue/rehearsal.json "${FORMA_HOME:-$HOME/.forma}/workflows/queue/"
centurion workflow rehearse "${FORMA_HOME:-$HOME/.forma}/workflows/queue"
```

`make test` checks without Centurion that the steps, gates and children a script
names are listed, and rehearses all of them when `CENTURION` names a Centurion
that can. A change to a script changes its manifest and its cases with it. The
source of a bundle stays at version 1: `forma` writes the version from what the
folder holds.

## Extract

It draws the graph of a [project](../docs/guides/projects.md) from the code of
its repositories, top down: the systems and what each needs from another, then,
of each system you choose, its parts and what it can do. Every step is a
proposal that you approve, correct or reject. Nothing reaches the graph before
an approval.

The `forma` program states what build files and imports state, with no model:
repositories, packages, declared dependencies, languages, tests and entry
points. A model judges only what that leaves open. Each proposed node says
which code it came from (`from`: repository, paths and revision), and a
repository or path that is not in the code is refused. A question the code does
not answer is kept as an open question in the graph.

| Path | What it is |
|---|---|
| [extract/extract/](extract/extract/) | The conductor `extract`: runs `forma extract-step`, asks at the gates |
| [extract/draft/](extract/draft/) | `extract-draft`: proposes one step, in one model turn with no tool |

### Run it

```sh
forma extract                # in a repository of the project
forma extract <project>      # from anywhere
```

You need a [Centurion](https://github.com/locusipse/centurion) newer than
0.4.0, a project whose repositories are on this machine, a git identity and
Claude Code signed in. The extract calls a model. In a repository that no
project claims, `forma extract` first asks what [`forma .`](../docs/guides/projects.md#opening-the-current-directory)
asks.

The first start asks for what is missing in Centurion's `config.toml`
([the first start](#the-first-start)).

An extract ends a day after it started, time at a prompt included, so answer
within the day. What you approved stays, and a new extract goes on from it.

The command starts the extract, or joins the one that is active for the
project, and shows it until it ends. Each proposal is read in full on the
screen before it can be approved: `a` or `r`, a reason or nothing, Enter, then
`y`. To correct a proposal, reject it and give what is wrong as the reason; to
leave it out, give `drop`.

| To | Run |
|---|---|
| Leave it running | `q`, or Ctrl-C in a text field |
| Come back to it | `forma extract` again; the same prompt is shown |
| See one by its run ID, also after it ended | `forma extract --run <id>` |
| Stop it; what you approved stays | `forma extract --stop` |

| Flag | Holds | Default |
|---|---|---|
| `--depth` | `systems`, `parts` or `features` | `features` |
| `--max-cost` | The most the extract may cost in USD, 0.05 to 50 | 10 |
| `--max-read` | The most bytes of facts one model turn is given, 8000 to 150000 | 60000 |

The flags set what a new extract is started with; an active one keeps its own. The default of each can be changed with
[`forma config`](../docs/guides/settings.md).

Without a terminal it prints the run's ID, plain progress lines and how to
answer, and exits when an answer is needed. It answers nothing: answers are
given on the screen.

| Exit code | Meaning |
|---|---|
| 0 | It ended, or you left it running |
| 1 | It failed or was stopped, a model turn of intake, repair, catch-up or onboarding gave nothing, or no project claims the repository and there is no terminal to ask on |
| 2 | Usage, or a file or connection that failed |
| 3 | Centurion or Claude Code cannot be used: not installed, not newer than 0.4.0, the folder not listed, or a daemon that does not start. Nothing of Forma's is changed |
| 4 | It waits for an answer and there is no terminal |

`forma` finds Centurion as `$CENTURION`, else the
[`centurion` setting](../docs/guides/settings.md), else the installed default
`$FORMA_INSTALLED_CENTURION`, else `centurion` on the `PATH`, else
`bin/centurion` in Centurion's home. It reads the run and answers it over the
daemon's socket
([Centurion's run contract](https://github.com/locusipse/centurion/blob/main/docs/run-contract.md)),
starts a daemon that retires when idle if none serves, and keeps it up while
the screen is open.

### The workflow

`forma extract` runs `forma/extract` from the folder `$FORMA_HOME/workflows`,
which `forma workflows` also writes by itself. It removes the `build` and
`build-unit` folders that an earlier Forma wrote there. An installer can point
Centurion at that folder. The workflow can be run without the command, with
`centurion delivery start forma/extract --input '{"project": "PRJ-..."}'` and
`centurion gate`; its inputs are `project` and `git`, and its options, given as
`"options": {"depth": "systems"}`, are `depth`, `max_cost_usd` and
`max_read_bytes`. `delivery start` gives the run the same day. `git`
is what the command reads of your git settings, as a JSON string by folder:
`{"<folder>": {"author_name": "", "author_email": "", "committer_name": "",
"committer_email": "", "ignore": ""}}`. A run started without it has no git
identity and ends with `graph`.

### What a step has of yours

Centurion gives each run an empty home of its own, so a step reads none of your
git configuration, ssh keys, credential helpers or logins. The command reads,
as you, what the steps need and puts it in the run's input (`forma extract`
itself, and for intake `forma intake`):

| Input | What | Where it is used |
|---|---|---|
| `git` | For the project folder and, for extract, each repository: the author and committer `git var` gives there. Extract also gets the path of your ignore file (`core.excludesFile`, else git's default); intake does not | The commits, and for extract what counts as a change that is not committed |

A step is also passed `PATH` and `TMPDIR`, as Centurion's daemon has them.
Nothing else of your git configuration applies in a run: a setting you have only
there, such as the filters of Git LFS or `core.autocrlf`, is not in effect.

### Gates

| Gate | Kind | Shows |
|---|---|---|
| `start-1` | approval | What will be read, what is left out and the cost limit, before any model call |
| `atlas-N` | approval | The proposed systems, what each needs, and the questions |
| `choose-N` | question | The systems; answer names, `all` or `none` |
| `parts-N`, `features-N` | approval | The parts, or the features, of one system |

A rejected proposal is drawn again with your reason, three times at most. The
result lists what was `added`, the `questions`, the proposals `applied`, what
was `rejected` or `failed`, `notes`, what was `left_out` of the reading,
`code_changes` and `cost_usd`. Its `state` is `done`, `stopped_at_cost` or
`not_started`.

If you edit the graph while a proposal waits, commit before you approve it: a
proposal is not added to a graph with uncommitted changes, and is listed as
`failed`.

| Failure | Why |
|---|---|
| `bad_input` | An input is out of its range |
| `graph` | The graph does not lint, has changes at the start that are not committed, or git has no identity |
| `repositories` | No repository of the project has a commit to read on this machine |
| `too_large` | The facts and the graph do not fit in `--max-read` bytes, even cut to the least |
| `nothing_drawn` | No model turn could be used |
| `forma_failed` | A `forma extract-step` command failed |

### What it writes, reads and may do

- Each approved proposal is a [change set](../docs/guides/graph.md#changing-a-graph)
  that is accepted, in one commit of the project folder, as you. Nothing is
  written into a code repository.
- A later run proposes only what is missing and changes no node that is there.
  Stop a run at any gate; what you approved stays.
- Code is read as committed at each repository's last commit. A commit made
  during a run is noticed: the proposal is drawn again.
- A large repository is summarised to fit a turn: the facts and what the graph
  holds take at most `--max-read` bytes. What was left out is said at the start
  gate and at each proposal, and listed in the result. A later step that cannot
  fit is listed as `failed`.
- Proposed nodes that require each other in a circle are named in the proposal:
  [`forma plan`](../docs/guides/graph.md) refuses such a graph.
- A turn costs at most 1 USD, and no turn starts that could pass the run's
  limit. A turn that reports no cost is counted as its whole limit.
- The run may execute one program, `forma`, with Forma's home as its working
  directory, and call the model. Centurion grants a program and not its
  arguments: that only `extract-step` is run rests on the workflow. Text in the
  code reaches the model as data, in a turn with no tool; a proposal is checked
  by `forma` and approved by you.
- `forma workflows` writes each workflow's version from all it holds, so an
  installed version never changes.
- Architecture nodes drawn from code carry `state: "kept"`: their code stands
  as it is. The format has no such field on a feature, which holds no code of
  its own.

### Its evals

[extract/draft/draft_eval.lua](extract/draft/draft_eval.lua) runs the draft on
two small repositories and checks that every repository and path is in the
facts, that what a node requires is there, that only what is missing is
proposed and that an open choice is asked.

```sh
cd loops
centurion --daemon never eval --out <a new folder> ./extract/...
python3 extract/testdata/record.py --centurion <program>    # after a change to the draft or to a task
```

**The recordings do not come from a model.** They were made with the stand-in
`extract/testdata/claude`, from replies written by hand. No live run has been
made. [tests/test_extract_loop.py](../tests/test_extract_loop.py) replays the
eval and runs whole runs through the gates when `CENTURION` names a Centurion
that loads workflow folders; otherwise those tests are skipped.
[tests/test_extract_command.py](../tests/test_extract_command.py) drives
`forma extract` through a pseudo-terminal against a stand-in daemon, and end to
end when `CENTURION` is set.
