// Command forma checks intent maps and generates specs from them. It never
// calls a model.
package main

import (
	"os"

	"github.com/locusipse/forma/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
