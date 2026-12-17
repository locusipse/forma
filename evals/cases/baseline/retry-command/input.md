A shell command called retry runs another command again when it fails.
`retry 3 curl -fsS https://example.test/health` runs the curl command up to
three times and stops at the first success. Before each attempt it prints
`attempt K of N` to standard error. When every attempt fails it exits with the
status of the last attempt. The count must be a positive whole number: anything
else prints one usage line to standard error and exits with status 2 without
running anything. The command's own output passes through unchanged. Waiting
between attempts is out of scope.
