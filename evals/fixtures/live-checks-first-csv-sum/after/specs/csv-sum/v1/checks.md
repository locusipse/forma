# Checks

Shape: checks-first. Version: v1 (draft until the Review section of `spec.md` says finished). Predecessor: none.
Source brief: engineer's brief for `csvsum FILE COLUMN`, quoted in `spec.md` (operator statement, this run).

## Fixtures and prerequisites

Every check assumes `csvsum` is an executable on `PATH` (how it is built is a build-phase choice). Each check runs in a fresh temp dir `$T` (`T=$(mktemp -d)`) and removes it afterwards (`rm -rf "$T"`). Fixtures use integers only, because the output format for non-integer sums is an open question (Q1). Each check can be run as a block under `sh`, and a check passes only if stdout, stderr and exit status all match.

Exercise status: **no check was run**. The project holds no implementation, and the shell was unavailable in this authoring session. Until `csvsum` exists, every check is expected red with `csvsum: command not found` (exit 127). That is an expected red, not an environment failure, only if `command -v csvsum` fails. If `csvsum` exists and a check fails any other way, treat it as a real failure.

| Check ID | Fixture | Command | Expected stdout, stderr and exit status | Observed result |
|---|---|---|---|---|
| TEST-1 | `a,b` / `1,10` / `2,20` / `3,30` | `csvsum f.csv b` | stdout `60`, stderr empty, exit 0 | not exercised |
| TEST-2 | same as TEST-1 | `csvsum f.csv a` | stdout `6`, stderr empty, exit 0 | not exercised |
| TEST-3 | `a,b` / `1,` / `,5` / `2,7` | `csvsum f.csv b` | stdout `12`, stderr empty, exit 0 | not exercised |
| TEST-4 | `a,b` / `,1` / `,2` | `csvsum f.csv a` | stdout `0`, stderr empty, exit 0 | not exercised |
| TEST-5 | `a,b` / `1,5` / `2,x` / `3,oops` | `csvsum f.csv b` | stdout empty, stderr `error: row 2: not a number`, exit 1 | not exercised |
| TEST-6 | `a,b` / `1,x` / `2,5` | `csvsum f.csv b` | stdout empty, stderr `error: row 1: not a number`, exit 1 | not exercised |
| TEST-7 | `a,b` only (header, no data rows) | `csvsum f.csv b` | stdout `0`, stderr empty, exit 0 | not exercised |
| TEST-8 | TEST-1 fixture | `csvsum f.csv zzz` | stdout empty, exit 2 | not exercised |
| TEST-9 | none; `missing.csv` does not exist | `csvsum missing.csv a` | stdout empty, exit 2 | not exercised |
| TEST-10 | `a,b` / `-4,1` / `10,2` | `csvsum f.csv a` | stdout `6`, stderr empty, exit 0 | not exercised |
| TEST-11 | `a,b` / `3,1` / `4,x` | `csvsum f.csv a` | stdout `7`, stderr empty, exit 0 | not exercised |

## Executable acceptance checks

Helper used by all blocks (run it first in the same shell):

```sh
run() { # usage: run FILE COLUMN ; captures out/err/status
  csvsum "$@" >"$T/out" 2>"$T/err"; echo $? >"$T/status"
}
expect() { # usage: expect STDOUT STDERR STATUS
  [ "$(cat "$T/out")" = "$1" ] && [ "$(cat "$T/err")" = "$2" ] && [ "$(cat "$T/status")" = "$3" ] \
    || { echo "FAIL: out=[$(cat "$T/out")] err=[$(cat "$T/err")] status=$(cat "$T/status")"; return 1; }
}
```

### TEST-1 sum of a column (positive)

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n1,10\n2,20\n3,30\n' > f.csv
run f.csv b && expect '60' '' 0 && echo PASS
cd /; rm -rf "$T"
```

### TEST-2 the named column is used, not the first or last (discriminating)

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n1,10\n2,20\n3,30\n' > f.csv
run f.csv a && expect '6' '' 0 && echo PASS
cd /; rm -rf "$T"
```

### TEST-3 blank cells count as zero

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n1,\n,5\n2,7\n' > f.csv
run f.csv b && expect '12' '' 0 && echo PASS
cd /; rm -rf "$T"
```

### TEST-4 column of only blank cells (boundary)

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n,1\n,2\n' > f.csv
run f.csv a && expect '0' '' 0 && echo PASS
cd /; rm -rf "$T"
```

### TEST-5 non-number reports the first bad data row, nothing on stdout

Two bad cells: the reported row must be the first (2), not the last (3).

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n1,5\n2,x\n3,oops\n' > f.csv
run f.csv b && expect '' 'error: row 2: not a number' 1 && echo PASS
cd /; rm -rf "$T"
```

### TEST-6 row numbers count data rows from 1, not the header (boundary)

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n1,x\n2,5\n' > f.csv
run f.csv b && expect '' 'error: row 1: not a number' 1 && echo PASS
cd /; rm -rf "$T"
```

### TEST-7 header and no data rows prints 0

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n' > f.csv
run f.csv b && expect '0' '' 0 && echo PASS
cd /; rm -rf "$T"
```

### TEST-8 unknown column exits 2 with empty stdout

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n1,10\n' > f.csv
run f.csv zzz
[ "$(cat "$T/out")" = '' ] && [ "$(cat "$T/status")" = 2 ] && echo PASS
cd /; rm -rf "$T"
```

### TEST-9 missing file exits 2 with empty stdout

```sh
T=$(mktemp -d); cd "$T"
run missing.csv a
[ "$(cat "$T/out")" = '' ] && [ "$(cat "$T/status")" = 2 ] && echo PASS
cd /; rm -rf "$T"
```

### TEST-10 negative numbers are numbers (positive)

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n-4,1\n10,2\n' > f.csv
run f.csv a && expect '6' '' 0 && echo PASS
cd /; rm -rf "$T"
```

### TEST-11 a bad cell in a different column does not matter

```sh
T=$(mktemp -d); cd "$T"
printf 'a,b\n3,1\n4,x\n' > f.csv
run f.csv a && expect '7' '' 0 && echo PASS
cd /; rm -rf "$T"
```

## Observed or expected results

Nothing was run (see prerequisites). Expected today: all eleven checks red with `csvsum: command not found`. Expected after a correct build: all eleven print PASS.

Wrong implementations these checks catch:

- Sums the first or last column: TEST-2 (and TEST-1 vs TEST-2 differ).
- Skips blank cells but errors on them, or treats them as non-numbers: TEST-3, TEST-4.
- Prints a partial sum before failing, or prints the error to stdout: TEST-5 and TEST-6 require empty stdout and the message on stderr.
- Reports the last bad row, or counts the header as row 0 or 1: TEST-5, TEST-6.
- Exits 1 for unknown column or missing file, or 0 with a message: TEST-8, TEST-9.
- Prints empty or nothing for a header-only file: TEST-7.
- Rejects a leading minus: TEST-10.
- Validates every column instead of only the named one: TEST-11.
