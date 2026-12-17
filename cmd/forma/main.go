// Command forma checks an architecture graph and writes its views, specs and
// build plan. It never calls a model.
package main

import (
	"os"

	"github.com/locusipse/forma/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
