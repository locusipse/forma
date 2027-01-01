# Projects

A project is a folder in Forma's home that holds an architecture
[graph](graph.md) and names the code repositories it is about. The code
repositories hold no Forma file: creating a project or adding a repository
changes nothing in them.

A repository is in one project. A project may have several repositories. The
program runs on macOS and Linux.

## Commands

| Command | What it does |
|---|---|
| `forma .` | Opens the project of the current directory on the [terminal screen](#the-terminal-screen) |
| `forma project new [--name N] [--as REPO] [dir]` | Creates a project from the repository `dir` is in |
| `forma project start [--name N] [--max-cost USD] [--file FILE \| prompt...]` | [Starts a project from a prompt](#a-project-from-a-prompt): makes it, drops the prompt into it and starts intake |
| `forma project add [--as REPO] <project> [dir]` | Adds that repository to a project, given by ID or name |
| `forma project list [--json]` | Lists the projects with their IDs, folders, repositories and paths |
| `forma project open [--no-open] [--port N] [--page DIR] <project>` | Opens a project on the [terminal screen](#the-terminal-screen) |
| `forma project version <project> [MAJOR.MINOR.PATCH]` | Reports the project's version and the next one, or sets it |
| `forma project scan [--json] <folder>` | Reports the [repositories of a folder](#projects-from-a-folder-of-repositories) and what their build files state |
| `forma project make [--try] <folder> <file\|->` | Makes projects from them as a plan says |
| `forma project onboard [--max-cost USD] [folder]` | Has a model [propose projects](#onboard-a-folder) of them, in Centurion, and makes what you approve |
| `forma repair [--project P\|--all] [--max-cost USD]` | [Repairs broken links](#repair-and-catch-up), in Centurion, one approval each |
| `forma catch-up [--project P] [--max-cost USD]` | [Brings pinned links forward](#repair-and-catch-up), in Centurion, after your approval |
| `forma change read\|try\|apply\|propose` | [Reads or changes a project's design](#changing-a-design-whole), whole or not at all |
| `forma link add [--pin] [--project P] <node> <other project> <item>` | [Links](#links-between-projects) a node to an item another project exposes |
| `forma link list [--project P] [--json]` | Reports each link and its state |
| `forma link check [--project P] [--json]` | Does the same and moves the records of following links whose item changed |
| `forma link move [--project P] <node> <item>` | Moves one record to the other project's latest commit |
| `forma link replace [--try] [--at C] [--project P] <node> <other project> <old item> [<item>...]` | [Replaces a link](#forma-link-replace) by links to the items that took its place |

`dir` defaults to the current directory. The project's name and the
repository's name default to the repository's folder name. A name is letters,
digits, dots, dashes and underscores, and does not start with a dot or a dash.

`forma project list` reports a project folder that cannot be read, lists the
others and exits 1. `--json` prints a list of objects with `id`, `name`,
`folder`, `project_version` when it has one, and `repositories`; a repository
has `name`, and `remote` and `path` when they are known.

## The project's version

A project has one version, `project_version` in `project.json`. A new project
starts at 0.1.0. A manifest without the key has no version yet.

`forma project version <project>` changes nothing. It prints the version, the
exposed items that differ from those at the commit that set it, and the number
it proposes:

| Since the version was set | From 1.0.0 | Before 1.0.0 |
|---|---|---|
| An exposed item was removed or changed | new major | new minor |
| An exposed item was added | new minor | new patch |
| Something else in the graph changed | new patch | new patch |
| Nothing changed | none | none |

With no version yet it proposes 0.1.0. Only committed state is compared, and
the command says when the graph has changes that are not committed.

In a shallow project folder whose history does not hold the commit that set the
version, it says so, compares and proposes nothing and exits 1:
`git -C <folder> fetch --unshallow` gets the rest.

With a number, it sets that version, which must be higher than the current
one. It is one commit that holds only `project.json`.

### Exposed items

An exposed item is an entry of `exposes` on a node that can be required from
outside the graph: one that is not parked, and whose parent is a system or the
product. A data model's item includes the entities it names. A change of the
entry's names, promise, budget, `takes`, `gives`, `fails` or entities is a
change of the item. A rename of its node or of the project is not.

## Links between projects

A node may require an item that another project of this home exposes. The
record is an entry of the node's `requires`; the
[graph guide](graph.md#links-to-another-project) holds its format.

The commands work on the project `--project` names, by ID or name, or else on
the project of the current directory. `<node>` is a full name or an ID ending.
The graph of that project must lint without errors.

Of the other project only committed state is read, and only its
[exposed items](#exposed-items). Nothing is written there.

### `forma link add`

`<item>` is the item's ID, or a name that one exposed item of the other project
has. When several have it, the command lists each with its node and its ID, or
`no ID` and the command that mints one. The ID is what is stored, so the item
needs one: `forma id --expose` mints it, and it counts once committed. The record holds
the other project's last commit and its version there. `--pin` writes a pinned
link; without it the link follows.

A link to the same project is refused, and so is a second link of one node to
the same item.

### `forma link check` and `forma link list`

Both report every link. `list` writes nothing in a project folder and exits 0
whatever the states.

`check` moves the record of a following link when its item differs from the one
at the checked commit. The node has then
changed, and if it is a unit it
[goes stale](graph.md#records-status-and-staleness), as does every unit that
requires it. Only units go stale: a link on a system makes nothing stale, so
put a link on the unit that uses the item. A record whose item did not change is not touched, and a pinned link is
never written. `check` exits 1 when a link is broken, or when a record could
not be written.

| State | Meaning |
|---|---|
| `current` | The item is as it was checked. Versions may have passed |
| `changed` | The item differs and the record was not moved: a pinned link, a `list`, or a file that could not be written |
| `moved` | This command moved the record |
| `broken` | The other project no longer exposes the item |
| `unresolved` | The other project is not in this home or cannot be read, or the checked commit is not in the history of its folder |

A broken or unresolved link is never written by `check`. A renamed node or
project changes no item. A renamed term of the item changes the item, and the
link still names it.

*Versions behind* counts the committed changes of the other project's
`project_version` after the checked commit. Each is said to change the item when
the item at its commit differs from the one at the version before, starting at
the checked commit. A change committed after the last version shows in the
state only.

### `forma link move`

Moves the record of one link, pinned or following, to the other project's last
commit. `<item>` is the item's ID or one of its names. It also records a commit
again after the other folder's history was rewritten. It refuses a broken link
and a project that cannot be read.

### `forma link replace`

Removes the node's link to `<old item>` and adds one to each `<item>`, in one
commit. With no `<item>` the link is only removed. The new links are pinned when
the old one was, else they follow. `--at` takes the other project's commit that
was looked at, in full or its first 12 characters or more, and refuses when its
last commit is another. `--try` says what it would do and writes nothing. It
answers as [`forma change apply`](#changing-a-design-whole) does, and the same
command again, after the change was made, says so and writes nothing.

A change that removes a link and adds none is kept as an accepted proposal that
says so.

### Commits

Adding a link and moving a record are each a commit in the project folder that
holds only the `node.json` files Forma wrote; one `check` makes at most one. A
file with changes that are not committed, staged or not, is left as it is:
`add` and `move` refuse, and `check` says which file and moves the others.

A command that was killed between its write and its commit leaves the record in
`node.json` with no commit. The record then reads as current. `check`, and
`move` when the record is already at the latest commit, name such a file on the
error stream: commit or restore it.

### `--json`

`list` and `check` print one object:

```json
{
  "project": "PRJ-...",
  "commit": "<the commit this command made>",
  "links": [
    {
      "node": "SVC-...",
      "node_name": "lending.loans",
      "other_project": "PRJ-...",
      "other_project_name": "shop",
      "item": "EXP-...",
      "item_names": ["run"],
      "follow": "pinned",
      "checked": {"version": "0.1.0", "commit": "<full hash>"},
      "state": "changed",
      "resolves": true,
      "versions_behind": 1,
      "versions": [{"version": "0.2.0", "commit": "<full hash>", "changes_item": true}],
      "uncommitted": false
    }
  ]
}
```

| Key | Value |
|---|---|
| `project` | The ID of the project that holds the links |
| `commit` | Left out when the command made no commit |
| `other_project_name` | `""` when the project cannot be read |
| `item_names` | The item's names now, else at the checked commit; `[]` when neither is known |
| `checked` | The record as it is after the command; `version` is left out while the other project had none |
| `was` | Only on a moved link: the record before |
| `resolves` | `true` for `current`, `changed` and `moved` |
| `versions_behind` | `null` when it cannot be counted |
| `versions` | The versions after the checked commit, oldest first; `changes_item` is `null` when a graph there cannot be read |
| `uncommitted` | The other graph has changes that are not committed, which are not read |
| `problem` | Only on a broken or unresolved link: why |
| `refused` | Only when the record could not be written: why |

## Changing a design whole

`forma change` is for a caller that must not leave a design half changed, such
as a program. It works on the project `--project` names, or else on that of the
current directory, and answers JSON. Exit codes: 0 done, 1 refused and nothing
written, 2 usage or I/O error.

| Command | What it does |
|---|---|
| `forma change read [--node <node>]...` | Gives the graph's hash, its commit, whether it has uncommitted changes and the nodes asked for |
| `forma change try <file\|->` | Makes the change in a copy and says what it would do |
| `forma change apply <file\|->` | Makes it, in one commit |
| `forma change propose <file\|->` | Keeps it as an open proposal, which `forma record` applies when accepted |

The input is one JSON object; an unknown key is refused.

| Key | Value |
|---|---|
| `graph` | The graph's hash that the change was made for. `apply` needs it |
| `edits` | Edits of the graph, as [`forma propose --edits`](graph.md#forma-propose---edits-file----from-drop---json-dir) takes them |
| `links` | Objects with `do` (`add`, `remove` or `move`), `node`, `project`, `item`, and for `add` and `move` optionally `pin` and `at` |
| `name`, `text`, `undo` | The proposal that keeps the change, why, and what it costs to undo: `cheap`, `costly` or `one-way`. `text` and `undo` are needed with `edits` and to remove a link |
| `from` | `{"name", "text", "statements"}`: a text kept as a drop that states what the edits add |
| `specs` | `true` writes the [specs](graph.md#specs-and-the-build-plan) in the same commit |
| `green` | A node, or `""` for the graph: the answer says whether it would be [green](graph.md#forma-green---json-dir-node) |
| `message` | The commit's message |

The answer of `try`, `apply` and `propose` has `applied`, `commit`, `graph` (the
hash afterwards), `files`, `links`, `specs`, `impact`, `warnings` and, when they
apply, `proposal`, `name`, `existed`, `green` and `before`. A refusal is
`{"forma":"change","version":1,"refused":"<kind>","why":"..."}`.

| `refused` | Why |
|---|---|
| `graph-changed` | The graph is not the one `graph` names |
| `uncommitted` | The graph has changes that are not committed (`try` and `apply`) |
| `edits` | The input, an edit or a proposal is refused |
| `links` | A link cannot be changed |
| `other-changed` | The other project is not at `at` |
| `files-changed` | A file the change writes was changed since it was read, or is a link |
| `cut-short` | An earlier change was [cut short](#a-change-that-is-cut-short) and is not put back |

`apply` marks its commit with the request. The same request again answers with
that commit and `"before": true`, and `"changed_since": true` when a file it
wrote has changed since: the change was made, and something else was done
after it. Only when the design is back to the hash in `graph`, as after a
revert, is the request applied again. A repeated `link replace` answers the same
way.

A caller that acts on what a person approved, such as a build, changes links
with `change apply` and `links`, which refuses a design other than the one in
`graph` and an `at` that the other project has moved past. `link replace` takes
no `graph`.

`propose` works from the last commit, so changes that are not committed do not
stop it: `graph` may be the hash of `read` or that of the last commit. It commits
the proposal alone. A proposal of the same name that is there is the answer, with
`"existed": true`, and what was edited in it since stays uncommitted.

### A change that is cut short

While `apply` writes, Forma's home holds a record under `changes/` of each file
as it was and as it becomes, and `.forma/change.json` in the project folder
marks which record that is. When the program is stopped while it writes, the
next `forma` command, or a `forma serve` or terminal screen that reads the
project, undoes it and says so: the files are as they were, or the commit was
already made and stands. A reader does not do this while another command is at
work, and answers that the change is not done (`forma serve` with 503). Until
then other programs can read some files as they were to be. The commits never
hold half a change.

Forma acts only on a record that its own home wrote, and only on files in
`graph/` and `generated/specs/` that no link leads away from. A
`.forma/change.json` that came with a folder, as with a cloned repository, or
that another Forma home made, is named and left alone: run a command with that
home, or delete the file.

A change also stays cut short, and `cut-short` says so, when git cannot be used
in the folder (a killed git leaves `.git/index.lock`: remove it), or when a file
it was writing has since been written by someone else: put the files as you want
them, commit them, and delete `.forma/change.json`.

Nothing is written through a link: `apply` refuses a file that is one or is in a
linked folder (`files-changed`).

## A project from a prompt

`forma project start` is run in the folder that is to become a project:

```sh
forma project start a till for a small shop
forma project start --file idea.md
```

The prompt is the words given, joined by one space, the file, or else the
standard input (also the word `-` alone). It is kept byte for byte, and may be
at most 100000 bytes as intake sends it to a model, where each line and quote
counts for more than itself. A text that starts with a dash, or holds a word
that does, is read as a flag among the words: give it with `--file` or on
standard input, as a program that calls this command should always do.

It makes a project of the folder's repository, puts the prompt into the inbox
as a drop named `prompt`, commits that drop and starts the
[intake](../../loops/README.md#intake) of it, which is shown as `forma intake`
shows it. Where the folder is in no repository it makes an empty one, with no
commit, and says so. That repository and the project's start on your git
`init.defaultBranch`. `--max-cost` bounds intake (default 10 USD, 0.05 to 50).
The limit is printed when a run is started, shown while a model works and said
again when the screen is closed. An intake that is joined keeps the limit it was
started with, and that one is shown.

Everything that can be refused is checked before anything is made: the prompt,
Centurion and Claude Code, git's identity, the name and the folder. In a
repository it is run at the root; a linked worktree counts as its main
repository. No repository is made of the root of the file system, your home
folder or one that holds it, a folder inside Forma's home or that holds it, a
folder that holds repositories or more than 20000 folders, or one with a
repository that git cannot read: run `git init` there yourself where that is
meant.

What was done for a folder is recorded under `start/` in Forma's home. After a
stop or a failure, the same command with the same prompt goes on, and makes no
second project or drop; while intake is active it joins it. Ctrl-C while the
project is made stops before intake starts. Another prompt is not added: the
command says to use `forma drop --commit` and `forma intake`, and commits the
first prompt if that was not done. Where the first start was cut short before
its prompt was kept, the new prompt is taken. A repository that another project
holds is refused. A prompt that is already a proposal, or was accepted, is said
to be so, and starts no intake unless the inbox has another new drop. A folder
that was moved or renamed counts as a new one.

## Projects from a folder of repositories

`forma project scan <folder>` reads the Git repositories below a folder: for
each its path, remote, last commit, size, languages, the start of its README and
the project that has it; which require which, as build files state it (Go, npm,
Cargo, Python, CMake, Zig, Git submodules); and what was skipped. A repository
is read at its last commit; nothing of it is run or written.

Repositories are looked for at most 4 folders down. Symbolic links are not
followed, and worktrees, submodules, bare repositories, hidden folders and
vendored or build folders are left out; a repository inside another is named as
skipped. A build file over 512 KB, or past the first 100 of a repository, is
named and not read, and one run takes at most 300 repositories, fewer when their
paths are very long. These are the dependencies read:

| File | Read |
|---|---|
| `go.mod`, `go.work` | `module`; `require` (not `// indirect`), `replace` and `use` |
| `package.json` | `name`; `dependencies`, `devDependencies`, `peerDependencies` and `optionalDependencies`, by name, folder (`file:`, `link:`, `portal:`, `./`, `../`), Git URL, `owner/repository`, `npm:` alias or archive address; `resolutions` with a folder or address; `workspaces` |
| `Cargo.toml` | the package name; `workspace.members`; each table of dependencies, by name, `path`, `git` and `package`; `patch` with a folder or repository |
| `pyproject.toml` | the project name; `project.dependencies`, `project.optional-dependencies` and `dependency-groups`; the Poetry dependency tables; `tool.uv.sources` |
| `CMakeLists.txt`, `*.cmake` | `project` (of `CMakeLists.txt`), `find_package`, `add_subdirectory`, and `GIT_REPOSITORY`, `URL` and `SOURCE_DIR` of `FetchContent_Declare` and `ExternalProject_Add` |
| `.gitmodules` at the root | each `url` |
| `build.zig.zon` | the name; each dependency, by name, `.path` or `.url` |

A value that a build computes is not seen. Among what is not read are
`overrides` in `package.json`, Cargo's `[replace]` and a top-level
`dependencies.name.path` key, and `build-system.requires` in `pyproject.toml`.
Look in the plan for a dependency stated in another way; a model may propose
one, marked as judged.

A project made from the folder starts on your git `init.defaultBranch`. A run
reads it in that folder, so one that a conditional include sets only for Forma's
home is not followed. A name git cannot start a branch with is refused before a
run starts.

`forma project make <folder> <file|->` takes the projects to make:

```json
{
  "digest": "<of scan>",
  "projects": [{"name": "shop", "existing": false, "repositories": ["api", "web"], "why": "..."}],
  "requires": [{"from": "shop", "to": "lib", "why": "..."}],
  "leave": ["docs"]
}
```

Every repository that is in no project is placed in one project or named in
`leave`. A requirement that build files state is added whether or not
`requires` has it, and one the other way round is refused. With `digest`, the
plan is refused when the repositories or projects changed since the scan, other
than by the plan itself. `--try` answers the plan and makes nothing.

No link can name a project before it exposes an item, so each requirement is
kept as a committed [drop](graph.md#forma-drop---commit---name-name---product-name-dir-file---)
in the requiring project.

A plan that is refused makes nothing and answers
`{"forma":"project-make","version":1,"refused":"plan","why":"..."}`, as for a
key that is not known, or
`folder-changed` for the digest.

A large folder takes a while: each project that is made is said on the error
stream, and `--limit <duration>` (such as `3m`) starts no further part once that
long has passed. The answer then has `"more": true` and the command exits 1:
run the same plan again until it has not. Each run makes at least one part. The
limit does not cover reading the folder, which every run does first.

A project that cannot be made does not stop the others. The answer lists
`made`, `failed`, `requires` (each with `kept`) and `skipped`, and the command
exits 1 when a part was not done. It is not one commit; running the same plan
again makes what is missing and nothing twice.

[Planar](#planar) is told of each project as `forma project new` tells it, and
is not needed.

## Workflows over projects

`forma project onboard`, `forma repair` and `forma catch-up` start a
[workflow](../../loops/README.md#workflows-over-projects) in Centurion, or join
the active one of the same folder or projects, and show it. They need what the
[loops](../../loops/README.md#run-it) need: Centurion, and Claude Code signed
in. `--run <ID>` shows a run, `--stop` stops the active one; what you approved
stays. A run that is joined keeps the options it was started with. A repair is
found by any of its projects: one that asks for links of only some of them
joins it, and one that would repair more is not started beside it. `--stop`
stops every repair that has one of the projects asked about, also for its other
projects, and names them all. Nothing is changed before you approve it. Planar is told of new
projects when it is installed, and is not needed.

### Onboard a folder

`forma project onboard [folder]` (default: the current directory) takes a folder
that holds repositories. A model proposes which of them form a project, you
approve the plan and say which new projects to
[extract](../../loops/README.md#extract), and the projects are made. In a
terminal the chosen extractions then start one after another; without one, the
commands that start them are printed. `--max-cost` bounds the proposals and the
extractions together (default 20 USD, at most 500). When every repository is in
a project, no model is called and no Centurion is needed: a plan that was not
carried out whole is finished, and chosen extractions that have not started are
started. What was approved is kept in Forma's home, under `onboard/`. Stopping
the command during an extraction starts no other.

A folder is told apart by its inode and, on macOS, the time it was made, kept
with what was approved and with a run. A folder renamed while its run is open starts no second run: give it
its name again, or stop the run and onboard it anew. A run started for another
folder at the same path is not joined and writes nothing: stop it with
`forma project onboard --stop`. What was approved for another folder at that
path is not taken up, and the command prints what extracts the projects chosen
then. A copy or a restored backup is another folder.

### Repair and catch up

`forma repair` looks for [links](#links-between-projects) whose item the other
project no longer exposes, in one project or with `--all` in every one. For
each, a model proposes what replaced it, or that nothing did; you approve, and
the link is replaced in one commit.

`forma catch-up` takes a project's pinned links that are behind. It says what
changed in what the project uses; where something did, a model drafts the fixes.
You approve the fixes and the moved links together, and they are committed once.
Where no change reaches the project, no model is called.

## Code and the graph

A project's `graph/placement.json` names the repository each path is in, and
`forma check <project folder>` checks each repository this machine has
([placement in a project folder](graph.md#placement-in-a-project-folder)).

## Opening the current directory

`forma .` looks for the project in this order:

1. The directory is inside a project folder: that project.
2. With [Planar](#planar), the project Planar names for the directory, when the
   repository Planar holds is the one the directory is in. A submodule or clone
   nested in that repository is not.
3. The path of its repository is recorded for a project.
4. The repository's `origin` remote is that of a repository in exactly one
   project. The repository's path is recorded if that name has no live path.

A linked worktree belongs to its main repository. A submodule is a repository
of its own. Two remotes are the same when their host and path are, so the SSH
and HTTPS forms of one address match, with or without `.git`.

When no project claims the repository, `forma .` asks one question: answer `n`
to start a project, or the number of a project to add the repository to it,
then Enter. Any other answer, an empty one or the end of input does nothing and
exits 1. When standard input is not a terminal it does not ask: it prints
`forma project new` and `forma project add <project>`, changes nothing and
exits 1. Outside a git repository it changes nothing and exits 1.

Before the question, at the top of a repository with others one or two folders
below it, up to three of them are named: what you answer is about the top one,
and `forma .` in an inner one is about that one. Submodules, worktrees, hidden
folders and vendored or build folders are not looked at for this.

## Drawing a project's graph from its code

`forma extract [project]` draws the graph of a project from the code of its
repositories, one approval at a time. It needs a
[Centurion](https://github.com/locusipse/centurion) newer than 0.4.0 (Forma
0.3.0 runs on 0.4.0). In a
repository that no project claims it asks what `forma .` asks. See
[extract](../../loops/README.md#extract).

## The terminal screen

`forma .` and `forma project open <project>` show one project as lists and
trees. The screen draws no graph; the web viewer does. It accepts, rejects and
edits nothing.

| View | Shows |
|---|---|
| Thread | The project's nodes as a tree. For the selected node: the system it is in, what uses it, what it relies on (`forma query thread` for a feature, `closure` for the others, with the depth), the [links](#links-between-projects) it relies on with their state, the specs generated from it (the first 40) and the records about it with their status |
| Decisions | The open questions and proposals in the order of `forma query queue`, oldest first: the text, the answers, the nodes each is about, the decisions that bind it and, of a proposal, its edits and the nodes they touched when it was proposed |
| Stale | The units that no build holds as they are now, and why, with those of which [it cannot be told](graph.md#a-repository-that-cannot-be-read) ([`forma units`](graph.md#forma-units)), nodes with results of another version of the graph, specs that are missing or differ from the graph, broken links and links to check. Links that are behind are listed apart: nothing is stale because of them |

Move with the arrows, open a branch with right, read the detail with Enter,
change the view with Tab, filter with `/`. `r` reads what is on disk again,
`?` lists the keys and `q` leaves.

| Key | Action |
|---|---|
| `o` | Serve the project to the web viewer, with the `--no-open`, `--port` and `--page` flags of the command. Ctrl-C returns to the screen |
| `e` | [`forma extract`](../../loops/README.md#extract) of the project, after `y` |

Extract runs as it does from the command line, with its own run screen and
approvals. When the command ends or you leave its run, press Enter to return. An
action that cannot work, such as extract with no Centurion installed, says why.

A graph that does not load, or a repository that is not on this machine, shows
its error where its content would be; the rest of the screen works.

Without a terminal, or with `TERM=dumb`, both commands draw nothing, serve
nothing and open no browser. They print what waits on you and what is stale, at
most ten lines of each kind.

| Exit code | Meaning |
|---|---|
| 0 | The screen was left, or the overview was printed, whatever waits or is stale |
| 1 | A part of the overview cannot be read: a graph with errors, a repository that is not on this machine or a link that cannot be read |
| 2 | Bad usage, or the project cannot be read |

## The viewer

The screen's `o` action and
[`forma explorer`](graph.md#forma-explorer---no-open---port-n---page-dir-dir)
serve the viewer in the foreground in the same way. For a project the server also says what each link's state
is and serves the linked projects' graphs, read-only
([other projects](graph.md#other-projects)).

## Forma's home

The home is `~/.forma`, or the folder `FORMA_HOME` names, which must be an
absolute path. It must be outside the code repositories.

```
<home>/config.toml          the settings, when any is set
<home>/projects/<project name>/project.json
<home>/projects/<project name>/graph/
<home>/repositories.json
<home>/planar.json        only with Planar
<home>/planar-pending.json  only with Planar, while a project is being made
```

A project folder is a local git repository with no remote. It ignores
`.forma/`, which holds what the program derives from the graph. A new graph
holds only the product node.

### Commits in a project folder

Forma commits what it writes there: creating a project is one commit, and
adding a repository, setting the version,
[adding a link and moving a record](#commits) and accepting a proposal with a
change are each another, as are `forma record --commit`, by which a queue moves a
record and intake keeps a change set you send back, and [`forma spec --commit`](graph.md#forma-spec---commit---json---git-json-dir).
Neither moves anything while a merge,
a cherry-pick or a revert is in progress. `forma record --commit` on a record that
is where it should be already commits what of it is not committed, so a move that
was cut off is mended by asking again.
A commit holds only the files Forma wrote, and for an
accepted change the proposal too, and the drop it was made from when the one
thing changed in it is that proposing marked it `processed`. Other edits in the
folder, staged or not, stay as they are. Recording a
path writes nothing in the folder and makes no commit.

The commits use your git identity. When git has none, the command says what to
set and changes no project. They run no git hook and are not signed.

An interrupt that arrives while Forma writes and commits is held, and the
command finishes. A command that was killed before its commit leaves
`project.json` changed: `forma project add` then refuses until the file is
committed or restored.

`forma project new` and `forma project add` warn when a project cannot be read,
because it may hold the same repository.

Adding a repository rewrites `project.json`. When that file has a change that
is not committed, the command refuses: commit or restore it first.

`forma lint`, `forma view` and the other graph commands take the project folder
as their `dir`.

### `project.json`

```json
{
  "forma": "project",
  "version": 1,
  "id": "PRJ-01a2a585-0d90-7689-9a19-bf85a08178b6",
  "name": "shop",
  "project_version": "0.1.0",
  "repositories": [
    {"name": "engine", "remote": "https://example.com/shop/engine.git"}
  ]
}
```

`version` is the version of the format; `project_version` is the project's.
The ID is made once and does not change. The file holds no local path. A
`remote` is left out when the repository has no `origin`, or when `origin` is a
local path or a `file://` URL. A password or token in the URL is not written.

### `repositories.json`

Where this machine has each repository. It is outside every project folder.

```json
{
  "forma": "repositories",
  "version": 1,
  "repositories": [
    {"project": "PRJ-01a2a585-0d90-7689-9a19-bf85a08178b6", "name": "engine", "path": "/work/engine"}
  ]
}
```

An unknown key in either file, a wrong version, a bad name or a repeated name
is an error that names the file.

## Planar

[Planar](https://github.com/locusipse/planar) keeps a registry of the projects
of a machine. Forma does not need it. With none, every command does what this
page says elsewhere. With one, the commands about projects (`.`, `project`,
`link`, `check` of a project folder, and the viewer of one) use it too.

`FORMA_PLANAR` names the Planar program by an absolute path; empty or `off`
turns it off. Unset, the [`planar` setting](settings.md) says the same, and with
none `planar` is looked for on `PATH`.

### What Forma tells and asks

- A new project and an added repository are told before anything is written. A
  repository that Planar holds for another project is refused, naming that
  project, and nothing is written. `planar project forget <ID>` drops a project
  that is gone. A `project new` that was killed before its folder was made is
  taken back by the next command (`planar-pending.json` in the home).
- `link add`, `check` and `move` tell what the project requires: for each other
  project the most versions any link is behind (unknown if one cannot be
  counted) and whether all of them resolve. `link list` tells nothing.
- The first command that finds a Planar, or finds another registry than before,
  tells it every project and the recorded paths of its repositories. Links
  follow with the next `link check`. A repository that Planar holds for another
  project is left out of what is told, and said once.
- Planar says which project a directory belongs to, and where a project folder
  is. A project folder that was moved is corrected with `planar project update
  <ID> --folder <path>`; Forma then lists and opens it there.
- A directory that no project claims in Planar is looked up in Forma's own
  files, and gets the same question when those do not claim it.

With Planar the projects listed are those of the home and those Planar knows
elsewhere with a `project.json` of that ID, such as the projects of another
Forma home. Their names count when a new project is named. When the home and
Planar have two folders for one project, such as after a home was copied,
Planar's is used, also by commands that write, and Forma says so.

### Which wins

`repositories.json` stays complete, so that Forma works when Planar is removed.
`planar.json` in the home keeps what the two last agreed on. Where a path
differs:

- what Forma changed since (also while Planar was not there) is told to Planar;
- else Planar's path is recorded in `repositories.json`, as after `planar
  project repo set`, or after Planar found that a repository moved;
- when they never agreed, Planar's path is taken unless only Forma's is there.

The project's name, ID and repositories are Forma's: a name or repository set
otherwise in Planar is replaced when Forma next tells the project. A project or
repository forgotten in Planar stays forgotten until Forma changes the project
or `forma project add` names it again.

Nothing about Planar is written in a project folder, and nothing is committed
there for it.

### When Planar fails

A Planar that has no registry, fails, gives an answer Forma does not know or
takes longer than 5 seconds is reported once on the error stream, as a line
that starts with `forma: planar:`. The command goes on with Forma's own files.
What was not told is told by a later command.

## A repository that moved, or another machine

A project may name a repository whose path is unknown or gone here. Add it
under that name, with `--as` when the folder has another name:

```sh
forma project add --as engine shop ~/work/engine-clone
```

Only `repositories.json` changes. A name whose recorded path still exists
cannot be given to another repository. When the project has a remote for the
name and the folder's `origin` is another one, `--as` is required, even if the
folder has that name.
