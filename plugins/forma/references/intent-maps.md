# Intent maps: the rules every map skill follows

An intent map states what one system does and where its boundaries lie, in
KDL version 2. A target profile states one platform it is built on. An
atlas lists the systems of a project and which may require which. The
`forma` program checks all three and generates specs from them; it never
calls a model. The skills draft and correct the sources, and the person
approves every step. The full vocabulary, with the tic-tac-toe example, is
in the `forma` repository's `docs/guides/intent-maps.md`.

## Before anything else

- The `forma` program must be on `PATH` (`forma --version`). If it is not,
  stop and say so: no skill writes a map it cannot validate.
- Run `forma validate` on what you drafted before you show it as done,
  and fix every error it reports. Report its warnings to the person.
- Save nothing the person has not seen, and commit nothing without their
  approval.
- Never edit a file the program generated (`partition/`, `specs/`,
  `forma.lock`): a correction goes to the source that owns it (see
  [Routing](#routing-a-correction)).

## Where things go

| The statement is about | It goes in |
| --- | --- |
| Which systems exist, and which may require which | `atlas.kdl` |
| What the system does: a domain, what it owns, a feature, a rule, an invariant, a term, a policy | the system's `intent/` |
| How it is built: language, runtime, folders, key bindings, file formats, libraries, a transport between units | the system's `targets/<name>.kdl` |
| Something no one has decided | a question for the person, never a node |

A platform detail in a map is a leak: "the player types 1 to 9" belongs to
a terminal target; "a player picks a cell" belongs to the map.

## The vocabulary

A system folder holds `intent/` (one `system` node and `feature` nodes,
over as many files as is readable) and `targets/`.

```kdl
system "name" {
    levels "core" "domain" "edge"          // lowest first
    actor "player" enters="ui"             // kind="schedule" for a timer
    term "mark" means="an X or an O"
    resource "clock" kind="time"
    policy "rejections" applies="all" {    // or applies="a" "b"
        must "every rejected request says why" id="rejections.1"
        never "..." id="rejections.2"
    }
    domain "rules" level="domain" {        // entry="concurrent"; serial by default
        owns "whose turn it is"
        invariant "no move is accepted once the game is over" id="rules.inv1"
        quality "a move is judged quickly" id="rules.q1" measure="time per move" limit="1 ms"
        exposes "rules.api" {
            op "place" { takes "cell"; gives "outcome" }
        }
        uses "board"                        // no line, no access
        depends "clock"
    }
    exports {                               // nothing is exported by default
        op "rules.place" as="place"
        term "mark"
    }
}

feature "place-mark" {
    in "rules"                              // the one domain that owns it
    touches "board"                         // others it changes
    needs "other-feature"
    calls "board.put"
    implements "place"                      // an operation of its own domain it provides
    intent "One sentence of why and what."
    accept "a mark placed in an empty cell stays there" id="place-mark.1"
    accept "..." id="place-mark.2" priority="should" {
        given "..."
        when "..."
        then "..."
    }
    frozen "board.api"
}

/-feature "parked" { ... }                  // parked: kept, not built
```

- Every `accept`, `invariant`, `quality`, `must` and `never` has an `id`:
  the owner's name and a number. Leave new ones without an id and run
  `forma fmt`, which assigns the next free id. An id is never reused.
- `implements "<operation>"` names, without the domain, the operations of
  the feature's own domain that it provides; one line may list several.
  Each operation has at most one implementer (`duplicate-implementer`),
  and a name the domain does not expose is `unknown-operation`. Give it
  for the domains that have features: a unit that calls such an operation
  then comes after the implementer's unit. Without it the unit comes after
  every feature unit of that domain, and `forma validate` warns
  `unimplemented-operation`, also for a call within the feature's own
  domain (which adds no `needs`). A domain with no features needs none.
- One plain sentence per rule. Cases are written later, per unit, by the
  case writer; never write scenarios in the map.
- A lower level never uses a higher one, and `uses` lines form no cycle.
- `draft` on its own line marks a map no one has approved yet; `forma
  project` refuses it. Remove it only on the person's word.

A target profile:

```kdl
target "terminal-c" {
    language "C" standard="C17"
    runtime "one native binary, run in a terminal"
    constraint "standard library only"
    layout {
        domain "rules" path="src/rules/"
        terms path="src/terms/"
    }
    bind "clock" to="the C library's time()"
    boundary-check "a file may include only headers its domain may use"
    feature "keyboard-pick" { in "ui"; ... }   // features only this platform has
}
```

An atlas:

```kdl
atlas "project" {
    system "game" at="game/" {
        requires "engine"
    }
    system "engine" at="engine/"
}
```

## The one question for each part

| The parts are | Then they are |
| --- | --- |
| Separate things with their own features, built and changed independently | Separate systems in the atlas, each with its own map |
| One thing that happens to be deployed in pieces | One system, whose target splits its domains across units |

## Routing a correction

| The correction is about | It lands in |
| --- | --- |
| Which systems exist, or which may require which | The atlas |
| What the system does, a rule, an invariant or a boundary | The intent map |
| A platform detail, such as a key binding or a file location | The target profile |
| How work is split or ordered | The intent map, through `needs`, `touches` or the domains |
| Wording only | The cached prose for that spec, `.forma/prose/<unit>/<slot>.md` |

## Agents

The agents in this plugin's `agents/` folder each do one narrow job. On a
host that dispatches subagents (Claude Code), dispatch the agent by name
with the inputs its file lists. On a host that does not (Codex), read the
agent's file and do its job as a separate step, with only the inputs it
names, before going on.
