# Game engine

A small game engine written as an architecture graph, with no code. It is the
graph the grain experiment starts from: a runner generates the code from it,
and the question is how fine the graph has to be for that code to be good.
The [graph guide](../../../docs/guides/graph.md) describes the files and the
commands.

## What is in it

| File | Holds |
|---|---|
| `graph/<ID>/node.json` | One node each: the product, the `engine` system, the two outside nodes it listens to (the clock and the input devices), the components, the features that land on them, and the records. A record's text is a `text.md` beside its manifest |
| `graph/placement.json` | The Go package folder of each component under `src/` |

The components are fine-grained where the inside matters and coarse elsewhere:

- `engine.math`, with the vector, matrix and transform under it. The three
  parts require no node. The math requires them and passes along the types and
  operations the rest of the engine uses, so a node outside the math requires
  `engine.math` and never one of its parts.
- `engine.ecs`, the entity component system, opened into the entity registry,
  component storage, queries and the scheduler. Its edge is `read-transform`,
  with read access that is safe during a render and a budget of 10,000
  transforms in 1ms. The storage is flagged: the inside matters there, and an
  accepted decision records the choice, the reason and the budget.
- `engine.renderer`, opened into the frame graph, the resource cache and the
  draw queue.
- `engine.game-state`, with its session record, and `engine.controls`.
- Four features: moving an entity, rendering a frame and pausing, which are
  for the player, and a frame trace, which is for the developers.
- Three records: an accepted decision (storage is archetype based), an open
  question that a variant race settles (which allocator backs the tables)
  and an open proposal (lift the ECS into a project of its own).

Every opened parent (`math`, `ecs`, `renderer` and `game-state`) requires the
parts it exposes through, and every other node requires the parent. Lint
enforces the second half: a node outside a parent that requires a part of it
is a `nested-reach` error.

Every type an edge names is a neutral type (`text`, `whole`, `number`, `truth`
or `bytes`, alone or after `list-of` or `optional`) or a term some node
exposes: `EntityId` and `TransformView` are exposed by the ECS, `Mat4` by the
matrix and passed along by the math, `Instant` and `Duration` by the clock.
An entity of a data model is a term only when the model exposes it, as
`session` exposes `Session`. A type no node exposes is an `unknown-type`
error.

Collapsing a region for the grain experiment means replacing the nodes nested
in `engine.ecs` or `engine.renderer` with the lines of the parent node, and
generating again. A collapse loses the rules the nested nodes stated, and
`forma impact` lists them. The `steer` case `game-engine-collapse-math`
collapses `engine.math` and checks that only the rules its request drops are
lost.

## The three first experiments

1. **Boundaries only.** Not in this folder. It runs on another project, with
   its exports and ownership written and nothing about the inside.
2. **The grain experiment.** This graph. Generate the engine as it is. Then
   collapse one region into one node, generate again and check whether the
   evals still pass and the code is acceptable. A region where they do needed
   no detail; a region where they do not is the grain that region needs.
3. **Sorting a real technical specification.** Not in this folder either. It
   sorts one existing specification into what moves to a node, what becomes a
   pattern and what becomes an eval or is left to the model.

## Running the commands

Run them from the repository root, with `forma` built by `make build` as
`bin/forma`:

```sh
bin/forma lint examples/graph/game-engine     # no errors, no warnings
bin/forma view examples/graph/game-engine     # .forma/view.sqlite
bin/forma spec examples/graph/game-engine     # generated/specs/<unit>.md, one for each component
bin/forma plan examples/graph/game-engine     # generated/plan.json, the units in waves
bin/forma evals examples/graph/game-engine    # generated/evals.json, for a runner
```

The first wave of the plan is the nodes that require no node, among them the
three parts of the math; the math is the second wave, and the ECS comes after
its four parts and the math, and the renderer after the ECS. The plan has 16
units in 9 waves.
`.forma/` and `generated/` are written by the commands and are not kept in
git ([.gitignore](.gitignore)).

## `src/` is generated

`graph/placement.json` names package folders under `src/` that do not exist.
A runner generates them from the specs in `generated/specs/`, one package for
each component, with a `go.mod` in the project folder. Then:

```sh
bin/forma check examples/graph/game-engine    # the imports against the requires lines
```

fails an import that crosses between two components the graph does not
connect. Until the runner has written `src/`, there is no `go.mod`, and
`forma check` prints a warning and nothing else:

```text
forma: warning: no go.mod in examples/graph/game-engine or in the folders above it up to the project folder, so no Go import is resolved; name the folder that holds it with --code
0 findings in 0 files
```

The warning names the folder it was given, and exit status is 0.

The patterns the components name (`ecs-archetype`, `frame-graph` and the
others) are only names and versions: the program does not read patterns yet.
