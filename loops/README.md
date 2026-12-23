# Loops

A loop drives the plugin's skills when no author is at the prompt. It is a
workflow file for [Centurion](https://github.com/locusipse/centurion), which
runs it: Forma runs no workflow, and the `forma` program and the plugin need
no Centurion. There are two: the [queue](#the-queue-loop) prepares open questions
for a decision, and [intake](#the-intake-loop) works what you drop into the graph.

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
