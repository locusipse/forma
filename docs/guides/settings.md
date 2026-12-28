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
| `forma config check [--json]` | Checks every value of the file and of the environment |

| Exit code | Meaning |
|---|---|
| 0 | Done |
| 1 | A value is refused, `check` found a problem, a change was not agreed, or the file cannot be used. Nothing was changed |
| 2 | Bad usage: the command line is not one of the three |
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

## Widening

A setting that widens what a run may do (a program Forma runs, or the money it
may spend) is set only by a person at a terminal, who types `yes`. This holds
for every change of it, a lower limit too. Without a terminal, as for a script
or an agent, `set` stops and prints the command for the person to run. An
environment variable or a flag is not gated.

## The file

The settings are in `config.toml` of [Forma's home](projects.md#formas-home):

```toml
planar = "off"

[extract]
max_cost = 20
```

It may be edited by hand: it holds tables, keys, strings, numbers and comments.
Multi-line strings are not read. `set` rewrites the one value, and keeps the
comments and the keys it does not know. To return a setting to its default,
remove its line. A value in the file that is not allowed stops `forma extract`
and the commands that start Centurion; a `planar` value that is not allowed is reported once
and Planar is not used.

## The documents

`list --json`:

| Field | Meaning |
|---|---|
| `format` | `config.v1` |
| `file` | The settings file, which need not exist |
| `settings` | One object for each setting |

A setting holds `name`, `kind` (`program`, `money`, `integer` or `choice`),
`default`, `value` (both strings; `""` is no value), `source` (`default`,
`file` or `env`), `env` (the overriding variable, `""` when there is none),
`allowed` (`choices`, or `min` and `max`, or a `note` in words) and `widens`
(a boolean).

`check --json` holds `format`, `file`, `problems` (each with `name`, `source`
and `problem`) and `unknown`, the keys of the file that are no setting.

A new field may be added under `config.v1`. A field that changes or goes takes
another `format`.
