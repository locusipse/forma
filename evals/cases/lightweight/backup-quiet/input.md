Add a `--quiet` flag to the `backup` command. With it, a successful run prints
nothing to standard output. Errors still go to standard error and the exit
status does not change. Without the flag the output is what it is today. There
is no short form: `-q` is not wanted.
