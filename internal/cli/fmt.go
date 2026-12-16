package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/format"
	"github.com/locusipse/forma/internal/intent"
)

func runFmt(args []string, out, errw io.Writer) int {
	fs := newFlags("fmt", "file-or-dir...", errw)
	check := fs.Bool("check", false, "write nothing; list the files that are not formatted and exit 1 if any")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if len(pos) == 0 {
		pos = []string{"."}
	}
	files, err := sourceFiles(pos)
	if err != nil {
		return fail(errw, err)
	}
	unformatted := 0
	for _, path := range files {
		f, problems, err := intent.ParseFile(path)
		if err != nil {
			return fail(errw, err)
		}
		if len(problems) > 0 {
			for _, p := range problems {
				fmt.Fprintln(errw, p)
			}
			return ExitProblems
		}
		var res format.Result
		if arch.InGraphFolder(path) || arch.IsGraphDoc(f.Doc) {
			g := arch.Format(f.Doc)
			res = format.Result{Out: g.Out, Assigned: g.Assigned}
		} else if f.Kind == intent.KindPartition {
			continue // generated: never rewritten by hand or by fmt
		} else {
			res = format.Source(f.Doc)
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return fail(errw, err)
		}
		if bytes.Equal(src, res.Out) {
			continue
		}
		unformatted++
		if *check {
			fmt.Fprintln(out, path)
			continue
		}
		if err := atomicfile.Write(path, res.Out); err != nil {
			return fail(errw, err)
		}
		fmt.Fprintln(out, path)
		for _, id := range res.Assigned {
			fmt.Fprintf(out, "  assigned id %s\n", id)
		}
	}
	if *check && unformatted > 0 {
		return ExitProblems
	}
	return ExitOK
}

// sourceFiles expands folders to the .kdl files below them.
func sourceFiles(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			out = append(out, p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path != p && (d.Name() == "node_modules" || d.Name()[0] == '.') {
				return filepath.SkipDir
			}
			if !d.IsDir() && format.IsSource(path) {
				out = append(out, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
