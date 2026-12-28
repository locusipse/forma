# Settings

`forma config` lists, sets and checks what a person can set for Forma on one
machine. It needs no other program. The output described here is a contract:
other programs read it, and `testdata/contract/config.json` holds one listing
that a test compares with what the program writes.

## Commands

| Command | What it does |
|---|---|
| `forma config list [--json]` | Every setting, its value and where that is set |
| `forma config set <name> <value>` | Checks the value, then writes it |
| `forma config unset <name>` | Returns a setting to its default by removing its line, a comment on that line too, and shows the line; the rest of the file stays. What the file does not set is said so, with exit 0 |
| `forma config check [--json]` | Checks every value of the file and of the environment |

| Exit code | Meaning |
|---|---|
| 0 | Done |
| 1 | A value is refused, `check` found a problem, a change was not agreed, or the file cannot be used. Nothing was changed |
| 2 | Bad usage: the command line is not one of these |
| 4 | The setting widens what a run may do and there is no person at a terminal. Nothing was changed |

A Forma without `config` exits 2.

## Settings

| Name | Kind | Default | Allowed | Overridden by | Widens |
|---|---|---|---|---|---|
| `centurion` | program | looked for on `PATH`, then in Centurion's home | an absolute path of a program | `CENTURION` | yes |
| `extract.depth` | choice | `features` | `systems`, `parts`, `features` | `--depth` | no |
| `extract.max_cost` | money | `10` | 0.05 to 50 (USD) | `--max-cost` | yes |
| `extract.max_read` | integer | `60000` | 8000 to 150000 (bytes) | `--max-read` | no |
| `planar` | program | looked for on `PATH` | an absolute path of a program, or `off` | `FORMA_PLANAR` | yes |

The `extract` settings stand for a flag that is not given to `forma extract`.

## Installed defaults

What installs Forma may name the Centurion of that install in
`FORMA_INSTALLED_CENTURION`. It stands below the file and above the search on
`PATH`, so a `centurion` setting of yours holds in an install. `CENTURION`,
which you set yourself, wins over both. `list` shows such a value with the
source `installed`. `check` reports one that names no program only when neither
the file nor `CENTURION` stands above it.

## Widening

`config set` and `config unset` change a setting that widens what a run may do (a program Forma
runs, or the money it may spend) only when a person at a terminal types `yes`.
This holds for every change of it, a lower limit too. Without a terminal, as
for a script or an agent, they stop and print the command for the person to
run. Unsetting what is not set needs nobody. Only these two are gated: an environment variable, a flag and an edit of the
file are not.

## The file

The settings are in `config.toml` of [Forma's home](projects.md#formas-home):

```toml
planar = "off"

[extract]
max_cost = 20
```

It may be edited by hand. It takes a part of TOML, one line at a time:
`[table]` lines, `key = value` lines and comments. A key is letters, digits,
`_` and `-`, with dots between parts, and a value is a string on one line, a
decimal number, `true` or `false`. Anything else, such as an array, an inline
or quoted table, a multi-line string or a key written twice, is refused with
the file and the line: nothing is then read from the file or written to it.
`set` rewrites the one value and keeps the comments and the keys it does not
know; of two at once, the second waits for the first. A `config.toml` that is a
link is written where it leads, and a link that leads nowhere is refused. To
return a setting to its default, use `config unset` or remove its line.

A value that is not allowed, or a line that is not read, stops `forma extract`
and the commands that start Centurion; for Planar it is reported once and
Planar is not used.

## The documents

`list --json`:

| Field | Meaning |
|---|---|
| `format` | `config.v1` |
| `file` | The settings file, which need not exist |
| `settings` | One object for each setting |

A setting holds `name`, `kind` (`program`, `money`, `integer` or `choice`),
`default`, `value` (both strings; `""` is no value), `source` (`default`,
`installed`, `file` or `env`), `env` (the overriding variable, `""` when there
is none), `installed_env` (the variable of an installed default, only where
there is one),
`allowed` (`choices`, or `min` and `max`, or a `note` in words) and `widens`
(a boolean).

`check --json` holds `format`, `file`, `problems` (each with `name`, `source`
and `problem`) and `unknown`, the keys of the file that are no setting.

A new field may be added under `config.v1`. A field that changes or goes takes
another `format`.
