// Command convert turns a graph written in KDL, the form Forma used before
// node folders, into node folders with JSON manifests. It is a one-time tool:
// it reads KDL, which the forma program no longer does, and writes what the
// program reads.
//
//	convert graph [-name product] [-product-id ID] <graph folder>      converts the folder in place
//	convert graph [-name product] [-product-id ID] -o <out> <graph folder>
//	convert pattern <pattern.kdl>                     converts the pattern in place
//
// A graph folder holds the .kdl files: atlas.kdl, one file for each system
// and placement.kdl. Each node becomes a folder named by its ID with a
// node.json, a record's text becomes text.md, the atlas becomes the product
// node that the systems and outside nodes take as their parent, and the
// placement becomes placement.json. The converter keeps every ID. It fails,
// and writes nothing, for a graph it cannot convert whole.
//
// The converter is a Go module of its own so that the forma program does
// not depend on a KDL reader. It vendors kdl-go (vendor/), so it builds with
// no network: go test ./... in this folder converts the KDL graphs of
// testdata and checks that the program answers the queries on the result
// as it answered them on the KDL (testdata/golden).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "graph":
		os.Exit(graphCmd(os.Args[2:]))
	case "pattern":
		os.Exit(patternCmd(os.Args[2:]))
	}
	usage()
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: convert graph [-name product] [-product-id ID] [-o out] <graph folder>\n       convert pattern <pattern.kdl>")
	os.Exit(2)
}

func graphCmd(args []string) int {
	fs := flag.NewFlagSet("graph", flag.ExitOnError)
	name := fs.String("name", "", "the name of the product node (default: the folder that holds the graph folder)")
	prodID := fs.String("product-id", "", "the ID of the product node (default: made from the IDs of the nodes)")
	out := fs.String("o", "", "write the node folders here and leave the KDL files (default: in place)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	dir := fs.Arg(0)
	res, err := ConvertGraph(dir, Options{Product: *name, ProductID: *prodID})
	if err != nil {
		fmt.Fprintf(os.Stderr, "convert: %v\n", err)
		return 1
	}
	dst := *out
	if dst == "" {
		dst = dir
	}
	if err := write(dst, res.Files); err != nil {
		fmt.Fprintf(os.Stderr, "convert: %v\n", err)
		return 1
	}
	if *out == "" {
		for _, f := range res.Source {
			if err := os.Remove(filepath.Join(dir, f)); err != nil {
				fmt.Fprintf(os.Stderr, "convert: %v\n", err)
				return 1
			}
		}
	}
	fmt.Printf("converted %d files of %s into %d files\n", len(res.Source), dir, len(res.Files))
	return 0
}

func patternCmd(args []string) int {
	if len(args) != 1 {
		usage()
	}
	src, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "convert: %v\n", err)
		return 1
	}
	res, err := ConvertPattern(src)
	if err != nil {
		fmt.Fprintf(os.Stderr, "convert: %s: %v\n", args[0], err)
		return 1
	}
	dir := filepath.Dir(args[0])
	if filepath.Base(dir) != res.Name {
		fmt.Fprintf(os.Stderr, "convert: %s is in a folder called %q and the pattern is %q: move it into patterns/%s/ first\n", args[0], filepath.Base(dir), res.Name, res.Name)
		return 1
	}
	if err := write(dir, res.Files); err != nil {
		fmt.Fprintf(os.Stderr, "convert: %v\n", err)
		return 1
	}
	if err := os.Remove(args[0]); err != nil {
		fmt.Fprintf(os.Stderr, "convert: %v\n", err)
		return 1
	}
	return 0
}

func write(dst string, files map[string][]byte) error {
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := filepath.Join(dst, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, files[name], 0o644); err != nil {
			return err
		}
	}
	return nil
}
