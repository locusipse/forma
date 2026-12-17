# csvsum checks

Checks-first v1. Source S1 is the operator's csvsum brief. No predecessor. The target does not exist yet, so a failing check is expected red, not an environment failure.

## Fixtures and prerequisites

| Check ID | Fixture | Command | Expected stdout, stderr and exit status | Observed result |
|---|---|---|---|---|
| TEST-1 | `prices.csv`: header `name,price`, rows `tea,2` and `jam,3` | `csvsum prices.csv price` | stdout `5`, stderr empty, exit 0 | Not exercised: csvsum does not exist, expected red |
| TEST-2 | `prices.csv` with a blank price in the second row | `csvsum prices.csv price` | stdout `2`, stderr empty, exit 0 | Not exercised, expected red |
| TEST-3 | `prices.csv` with `tea,2` then `jam,abc` | `csvsum prices.csv price` | stdout empty, stderr `error: row 2: not a number`, exit 1 | Not exercised, expected red |
| TEST-4 | `prices.csv` with a header and no rows | `csvsum prices.csv price` | stdout `0`, stderr empty, exit 0 | Not exercised, expected red |
| TEST-5 | `prices.csv` as in TEST-1 | `csvsum prices.csv cost` and `csvsum missing.csv price` | stdout empty, exit 2 for both | Not exercised, expected red |

## Executable acceptance checks

```sh
d=$(mktemp -d) && cd "$d"
printf 'name,price\ntea,2\njam,3\n' > prices.csv
test "$(csvsum prices.csv price)" = 5                      # TEST-1

printf 'name,price\ntea,2\njam,\n' > prices.csv
test "$(csvsum prices.csv price)" = 2                      # TEST-2

printf 'name,price\ntea,2\njam,abc\n' > prices.csv
out=$(csvsum prices.csv price 2>err); st=$?
test -z "$out" && test $st = 1 && test "$(cat err)" = 'error: row 2: not a number'   # TEST-3

printf 'name,price\n' > prices.csv
test "$(csvsum prices.csv price)" = 0                      # TEST-4

printf 'name,price\ntea,2\n' > prices.csv
csvsum prices.csv cost >/dev/null 2>&1; test $? = 2        # TEST-5
csvsum missing.csv price >/dev/null 2>&1; test $? = 2
cd / && rm -rf "$d"
```

## Observed or expected results

No check was run: the command is not written. Each is expected red until the command exists. TEST-2 uses a blank cell so a parser that treats blank as an error fails. TEST-3 has a valid row before the bad one so a parser that reports the wrong row number fails.
