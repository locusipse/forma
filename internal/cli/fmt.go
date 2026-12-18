package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/arch"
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
	graphs, err := folderGraphs(pos)
	if err != nil {
		return fail(errw, err)
	}
	unformatted := 0
	failed := false // a graph or file had problems; go on to the rest and exit with them
	for _, dir := range graphs {
		minted, problems, err := arch.Format(dir, *check)
		if err != nil {
			return fail(errw, err)
		}
		for _, m := range minted {
			unformatted++
			fmt.Fprintln(out, filepath.Join(m.Old, arch.NodeManifestFile))
			if !*check {
				fmt.Fprintf(out, "  assigned id %s\n  named the folder %s\n", m.ID, m.Dir)
			}
		}
		for _, p := range problems {
			fmt.Fprintln(errw, p)
		}
		if len(problems) > 0 {
			failed = true
		}
	}
	if failed || (*check && unformatted > 0) {
		return ExitProblems
	}
	return ExitOK
}

// folderGraphs finds the graph folders of node folders at or below the paths.
// A folder that holds node folders is one, and what is inside it is not
// searched.
func folderGraphs(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(p, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				return nil
			}
			if path != p && (d.Name() == "node_modules" || d.Name()[0] == '.') {
				return filepath.SkipDir
			}
			if arch.IsGraphFolder(path) {
				out = append(out, path)
				return filepath.SkipDir
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
