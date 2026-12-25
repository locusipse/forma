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
| `forma .` | Opens the project of the current directory in the viewer |
| `forma project new [--name N] [--as REPO] [dir]` | Creates a project from the repository `dir` is in |
| `forma project add [--as REPO] <project> [dir]` | Adds that repository to a project, given by ID or name |
| `forma project list [--json]` | Lists the projects with their IDs, folders, repositories and paths |
| `forma project open [--no-open] [--port N] [--page DIR] <project>` | Opens a project in the viewer |

`dir` defaults to the current directory. The project's name and the
repository's name default to the repository's folder name. A name is letters,
digits, dots, dashes and underscores, and does not start with a dot or a dash.

`forma project list` reports a project folder that cannot be read, lists the
others and exits 1. `--json` prints a list of objects with `id`, `name`,
`folder` and `repositories`; a repository has `name`, and `remote` and `path`
when they are known.

## Opening the current directory

`forma .` looks for the project in this order:

1. The directory is inside a project folder: that project.
2. The path of its repository is recorded for a project.
3. The repository's `origin` remote is that of a repository in exactly one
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

## The viewer

`forma .`, `forma project open` and
[`forma explorer`](graph.md#forma-explorer---no-open---port-n---page-dir-dir)
serve in the foreground in the same way and take the same `--no-open`, `--port`
and `--page` flags.

## Forma's home

The home is `~/.forma`, or the folder `FORMA_HOME` names, which must be an
absolute path. It must be outside the code repositories.

```
<home>/projects/<project name>/project.json
<home>/projects/<project name>/graph/
<home>/repositories.json
```

A project folder is a local git repository with no remote. It ignores
`.forma/`, which holds what the program derives from the graph. A new graph
holds only the product node.

### Commits in a project folder

Forma commits what it writes there: creating a project is one commit, and
adding a repository to it is another. A commit holds only the files Forma
wrote. Other edits in the folder, staged or not, stay as they are. Recording a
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
  "repositories": [
    {"name": "engine", "remote": "https://example.com/shop/engine.git"}
  ]
}
```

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
