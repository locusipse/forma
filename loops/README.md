# Loops

A loop drives the plugin's skills when no author is at the prompt. It is a
workflow file for [Centurion](https://github.com/locusipse/centurion), which
runs it: Forma runs no workflow, and the `forma` program and the plugin need
no Centurion. There are four: the [queue](#the-queue-loop) prepares open questions
for a decision, [intake](#the-intake-loop) works what you drop into the graph,
[extract](#extract) draws a graph from existing code, and [build](#build) builds
code from a graph.

The queue and intake are installed with [install.py](install.py), each for one
graph. Extract and build are loaded by Centurion from a folder that `forma`
writes.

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
| [install.py](install.py) | Fills in the grants for one project and installs the bundles of the loop `--loop` names, the queue unless you say otherwise |

`brief` and `group` read the plugin's
[queue skill](../plugins/forma/skills/queue/SKILL.md) from this checkout when
they run and send it to the model as it is. There is no copy of a skill in this
folder, and a test fails if one appears that differs. The question the loop
stops on, and that it needs an approval, come from the skill's
[questions.json](../plugins/forma/skills/queue/questions.json).

Lua checks each reply and never repairs it: every record is in exactly one
group, a choice is one of the record's options word for word, a decision it
follows is one that binds the record, and what a group
costs to undo is worked out from its records. A reply that fails gets one more
turn, told what was wrong. A second failure of the same turn ends the run before any gate.

### Run it

You need Centurion, the `forma` program, a git checkout of this repository and
Claude Code signed in. The run calls a model: at most 1 USD for each turn that
writes briefs and 2 USD for each that groups.

```sh
make build
python3 loops/install.py --project <the folder that holds graph/> --forma bin/forma
centurion delivery start forma-queue@1 --wait
```

`install.py` prints the exact start command. When the run waits, read the
gate and answer it, once for each group:

```sh
centurion gate list <run>
centurion gate approve <run>
centurion gate reject <run> --reason "..."
```

Start it with `centurion delivery start`, not `run start`: a run has a
deadline that counts the time spent at a gate, and only the first allows a day.

### Limits

- One model turn groups the whole queue, so a run takes the oldest records that
  fit in it, between 100 and 200 of ordinary length, and lists the rest as `waiting`. A
  group has at most 12. A record too long for one turn or one gate with its decisions is left
  out and listed as `oversized`.
- Nothing checks that a choice obeys the decision it names, or that a decision it
  ignored did not apply. The gate shows the names for you to judge.
- The grants name absolute paths, and Centurion keeps an installed version as it
  was. For a second project, or after the project, the checkout or the `forma`
  program moved or the loop's files changed, give `--database` a new file. Then
  give the same `--database` to every `centurion` command.
- A run waits for a day at most. The groups you have not answered by then are
  lost with their briefs, and their records stay open.
- The gates come one at a time, and an answer is approve or reject. To take
  another option for one record, reject the group and move the record yourself.
- Centurion has no kinds of gate. The gate's name, `approval-1` and so on, says
  which kind it is, and nothing in Centurion enforces it.

### Its evals

`brief` and `group` have an eval beside them, run by `centurion eval` against
recorded replies. [The evals guide](../evals/README.md) says what is checked, how the
recordings were made and what they do not show.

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
   change costs to undo, the lines it did not use, what was inferred and what was
   stated, with the words.
6. Approved, `forma record` applies the whole change. Rejected, nothing is
   applied, your reason is kept on the proposal and the drop is `new` again: the
   next run reads the reason.

Before you approve, it writes two things to your graph: the open proposal, and
the drop's status with its unused lines. The copy is a temporary folder of the
`forma` program and is gone when the command ends.

| Path | What it is |
|---|---|
| [intake/intake/](intake/intake/) | The conductor: reads the inbox, runs `forma`, asks at the gates |
| [intake/draft/](intake/draft/) | Drafts the edits of one drop, in one model turn and at most one repair |

```sh
forma drop notes.md
python3 loops/install.py --loop intake --project <the folder that holds graph/> --forma bin/forma
centurion delivery start forma-intake@1 --wait
centurion gate approve <run> --note "<your answer>"    # a question gate
centurion gate approve <run>                           # a change set
centurion gate reject <run> --reason "..."
```

A drop costs at most 2 USD for each model turn. It takes one or two turns, and
up to eight when the model asks questions and its drafts are refused.

What to know:

- A run takes 10 drops and lists the rest as `waiting`. The drop and the whole
  graph must fit one turn, about 150 KB, or the drop is `oversized`.
- Drops are worked one after another, each against the graph the last left. A
  gate that is not answered holds the rest.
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

You need [Centurion](https://github.com/locusipse/centurion) with workflow
folders, a project whose repositories are on this machine, a git identity and
Claude Code signed in. The extract calls a model. In a repository that no
project claims, `forma extract` first asks what [`forma .`](../docs/guides/projects.md#opening-the-current-directory)
asks.

The first time, it prints the lines to add to Centurion's `config.toml`, which
it never edits itself:

```toml
[workflow_folder."forma"]
path = "/home/you/.forma/workflows"
```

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

The flags set what a new extract is started with; an active one keeps its own.

Without a terminal it prints the run's ID, plain progress lines and how to
answer, and exits when an answer is needed. It answers nothing: answers are
given on the screen.

| Exit code | Meaning |
|---|---|
| 0 | It ended, or you left it running |
| 1 | It failed or was stopped, or no project claims the repository and there is no terminal to ask on |
| 2 | Usage, or a file or connection that failed |
| 3 | Centurion or Claude Code cannot be used: not installed, too old, the folder not listed, or a daemon that does not start. Nothing of Forma's is changed |
| 4 | It waits for an answer and there is no terminal |

`forma` finds Centurion as `$CENTURION`, else `centurion` on the `PATH`, else
`bin/centurion` in Centurion's home. It reads the run and answers it over the
daemon's socket
([Centurion's run contract](https://github.com/locusipse/centurion/blob/main/docs/run-contract.md)),
starts a daemon that retires when idle if none serves, and keeps it up while
the screen is open.

### The workflow

`forma extract` runs `forma/extract` from the folder `$FORMA_HOME/workflows`,
which `forma workflows` also writes by itself. An installer can point Centurion
at that folder. The workflow can be run without the command, with
`centurion delivery start forma/extract --input '{"project": "PRJ-..."}'`
and `centurion gate`; its inputs are `project`, `depth`, `max_cost_usd`,
`max_read_bytes` and `git`. `delivery start` gives the run the same day.
`git` is what the command reads of your git settings, as a JSON string by
folder: `{"<folder>": {"author_name": "", "author_email": "",
"committer_name": "", "committer_email": "", "ignore": ""}}`. A run started
without it has no git identity and ends with `graph`.

### What a step has of yours

Centurion gives each run an empty home of its own, so a step reads none of your
git configuration, ssh keys, credential helpers or logins. The command reads,
as you, what the steps need and puts it in the run's input:

| Input | What | Where it is used |
|---|---|---|
| `git` | For the project folder and each repository: the author and committer `git var` gives there, and the path of your ignore file (`core.excludesFile`, else git's default) | The commits, and what counts as a change that is not committed |
| `env` | Build only: `GOCACHE`, `GOMODCACHE` and `RUSTUP_HOME` | The commands of the evals |

A step is also passed `PATH` and `TMPDIR`, and in a build `XDG_CACHE_HOME`,
`GOPATH` and `LANG`, as Centurion's daemon has them. Nothing else of your git
configuration applies in a run: a setting you have only there, such as the
filters of Git LFS or `core.autocrlf`, is not in effect.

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

## Build

`forma build` builds the units of a project's graph, wave by wave of its
[build plan](../docs/guides/graph.md#specs-and-the-build-plan), and commits each
unit that passes its evals to a new branch of its repository.

```sh
forma build                      # in a repository of the project
forma build <project>            # from anywhere
forma build --node <node>        # the units of a node or cluster, and what they require
```

You need what [extract](#extract) needs: Centurion with workflow folders and
Forma's folder listed, a git identity and Claude Code signed in. The command
also behaves as extract's does: it starts a build or joins the active one, `q`
leaves it running, `--run <id>` shows one, `--stop` stops it, and the
exit codes are the same as [extract's](#extract). A build where some units passed and others
failed exits 0; one where none passed exits 1.

| Flag | Holds | Default |
|---|---|---|
| `--max-cost` | The most the model turns may cost in USD, 0.05 to 50 | 10 |
| `--node` | A node or cluster: only its units, and what they require | all |

Only units that are stale or were never built are built. With nothing to build
it says so and starts no run. A unit counts as built when the history a build
starts from holds a commit that built it as the graph now describes it. A change
to its spec, its placement or a unit it requires makes it stale, and so does a
later change that removes a file one of its builds added or changed, or puts it
back as it was. A file that was gone already when the unit was last built does
not count. A command that stops passing on the branch is reported, and does not
by itself make the unit stale.

The record of what was built is in the commit messages, one commit for each unit.
Merge a build branch; do not squash it. A squashed commit is read as the build of
one unit only, and the others are built, and paid for, again.

An accept line of a feature that lands on several units is run only once all of
them are built. Until then it is not run, it counts against no unit, and the gate
says which unit is missing. The build of the last missing unit runs it, and a
unit that fails it there is not committed.

An accept line of a feature that lands on units in more than one repository is
run by no build, because no build has their code in one place. It is not judged
either. It is a `skip` that says so, it counts against no unit, and the gate
names the first five and counts the rest. A result that another runner reported
for it, loaded with `forma results`, stays when a build of the same graph records
its own. The same holds for a budget that names no command.

### What happens

1. The plan and the evals are read by `forma`, and the run stops at one gate,
   `begin-1`. It shows the units by wave, the repositories, the branch, the
   commands the evals run and the most the models may cost. Until you approve it,
   nothing is written in a repository and no model is called.
2. The units of one wave are built at the same time, four at most. Each has a
   worktree of its own under `$FORMA_HOME/builds`, detached at the build branch.
3. The builder is one model turn after another. It is given the unit's spec, the
   names of the repository's files and the files it asks for, and answers with
   files to write. It is not given a file whose closest placed folder, or whose
   placed file, in `placement.json` is that of a unit it requires or is judged
   with. A unit placed at the repository's root hides nothing, and with no
   placement the builder can read the whole repository. It has no tool: `forma` writes them, in that worktree only,
   through no link and into no `.git`.
4. The commands the evals name run on the result, each in a worktree that is
   removed again. When the branch has moved since, they run again on what would
   be committed. A unit whose commit would remove or revert what an earlier
   build added or changed is not committed. The other evals go to a judge: separate turns with their own
   instructions, which read files and write nothing. A pass with no evidence is a
   fail.
5. A unit with no failing eval is one commit, `Build: <unit>`. A unit that fails
   goes back to the builder with what failed, three attempts in all. A unit that
   keeps failing stops the units that require it, and no other.
6. The commands of the units built before the branch's last commit run again on
   it, and their results are what they do there. A judge's pass is kept in the
   unit's commit with the names of the files the judge was given, also those it
   asked for that were not there. It is a `skip` once one of those files or the
   unit's code changes, and it is not judged again. The unit's code is the files
   whose closest placed folder is that of the unit or of one it requires or is
   judged with, and
   the files any build of those wrote. For a unit with no folder, it is also
   every file that was in the repository and is changed or removed. This holds
   too when another unit of the same wave changes it before the commit.

   The commit also names the tree the build committed. When the commit holds
   another tree, as after an amend, a rebase onto other code or a squash, its
   judge's passes are a `skip` and its commands run again. The unit still counts
   as built. An amended message alone changes nothing.
7. The results are loaded as [`forma results`](../docs/guides/graph.md#forma-results-dir-file)
   does, so the graph shows them, and the worktrees are removed. An eval that
   did not run is a `skip`, and so are the evals of nodes that are no unit, such
   as a system: no build runs them.

The branch is `forma/build-<n>`, from your `HEAD`, or from an earlier build
branch that holds it. Your checkout and your branches are not touched, and
nothing is merged, pushed or deleted. A repository with changes that are not
committed, and a graph with changes that are not committed or that changed after
the plan, are refused before anything is written.

### What runs on your machine

- **The builder runs nothing.** It cannot run a command or a test.
- **The evals' commands run its code, as you, with your files and your network,
  and no sandbox.** Their `HOME` is the run's own, empty at its start and kept
  for the run, and `GIT_CONFIG_NOSYSTEM` is set
  ([what a step has of yours](#what-a-step-has-of-yours)). What a tool keeps or
  is set up with under your home is not there: a package installed with
  `pip install --user`, settings written by `go env -w` or in `~/.npmrc`,
  cargo's downloaded crates, your git identity (a test that commits sets its
  own) and logins to private module or package servers. Go's two caches and
  rustup's toolchains are yours, by the `env` input. `make test` runs whatever Makefile and tests the builder
  wrote, so a builder can also change what a command eval checks. Read the
  commands at the gate. They get no variable whose name starts with `FORMA_`,
  `CENTURION_`, `PLANAR_`, `ANTHROPIC_`, `CLAUDE_`, `OPENAI_`, `CODEX_` or
  `GIT_`, apart from `GIT_CONFIG_NOSYSTEM`; each has five minutes. A command that outlives its run, as when the
  daemon is killed, is not ended, and no further one starts when the step is
  signalled to stop. `--stop` waits a minute at most for them before it removes
  the worktrees.
- The run itself may execute one program, `forma`, and call the model. Text of
  the graph and of the code reaches a model only as data: it cannot approve,
  widen a grant or name a command. The commands are those the graph's evals name.

### Limits

- A model turn costs at most 1 USD and takes at most ten minutes. The units of a
  wave share what is left of `--max-cost`, and a turn that reports no cost is
  counted as its whole limit.
- Placed paths are compared as they are written, apart from letter case. A path
  that goes through a link, or whose accents are stored in another Unicode form
  than the repository's, does not match its files: they are not hidden from a
  builder, and a change to them does not make a judge's pass a `skip`.
- A turn is given at most 40 KB of spec and 60 KB of files. A file over 40 KB is
  not given and not written over.
- One build takes 60 units at most; use `--node` for a part of a larger graph.
  So does a build whose commands and waves do not fit the gate.
- With `--node`, when the commands of everything built do not fit the gate, only
  those of the part's units run again. The gate says so, and the others are
  recorded as `skip`.
- A build ends a day after it started, time at the gate included.
- The daemon may die and be started again: the run goes on. A turn that was in
  flight is lost, counted as its whole limit, and tried again.
- When a run is stopped or fails while no `forma build` shows it, its worktrees
  stay until the next `forma build` of the project records what it committed and
  removes them.

### The workflow

| Workflow | What it does |
|---|---|
| `forma/build` | Plans, asks, runs the waves, records and cleans up. Inputs `project`, `node`, `max_cost_usd`, `git`, `env` ([what a step has of yours](#what-a-step-has-of-yours)) |
| `forma/build-unit` | Builds one unit: the builder's turns, the evals, the judge's turns and the commit |

Both run the steps of `forma build-step` (`forma build-step help` lists them).
The result of a run has `state` (`done`, `stopped_at_cost`, `not_started` or
`nothing`), `branch`, `built`, `failed`, `blocked`, `notes`, the counts `pass`,
`fail` and `skip`, and `cost_usd`.

### Its evals

The builder's turn and the judge's are one script,
[build/turn/turn.lua](build/turn/turn.lua), with
[turn_eval.lua](build/turn/turn_eval.lua) beside it.

```sh
cd loops
centurion --daemon never eval --out <a new folder> ./build/...
python3 build/testdata/record.py --centurion <program>    # after a change to the turn or to a task
```

**The recordings do not come from a model.** They were made with the stand-in
`build/testdata/claude`. One live build has been run, of two small units.
[tests/test_build_loop.py](../tests/test_build_loop.py) replays the eval and
[tests/test_build_command.py](../tests/test_build_command.py) drives the command
and whole runs; those that need a Centurion are skipped unless `CENTURION` names
one.
