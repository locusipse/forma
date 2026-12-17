`csvsum FILE COLUMN` prints the sum of the numbers in the named column of a CSV
file that has a header row. COLUMN is a header name. A blank cell counts as
zero. A cell that is not a number makes the command print
`error: row N: not a number` to standard error, print nothing to standard
output and exit with status 1, where N counts data rows from 1. An unknown
column or a missing file exits with status 2. A file with a header and no data
rows prints 0.
