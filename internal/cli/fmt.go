package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/diag"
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
		minted, problems, err := arch.FormatFolders(dir, *check)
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
	files, err := sourceFiles(pos)
	if err != nil {
		return fail(errw, err)
	}
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			return fail(errw, fmt.Errorf("read %s: %w", path, err))
		}
		doc, problems, err := parseKDL(path, src)
		if err != nil || len(problems) > 0 {
			if !arch.InGraphFolder(path) {
				continue // not a graph file: fmt leaves it alone
			}
			if err != nil {
				return fail(errw, err)
			}
			for _, p := range problems {
				fmt.Fprintln(errw, p)
			}
			failed = true
			continue
		}
		if !arch.InGraphFolder(path) && !arch.IsGraphDoc(doc) {
			continue // not a graph file: fmt leaves it alone
		}
		res := arch.Format(doc)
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
			if arch.IsFolderGraph(path) {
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
			if !d.IsDir() && strings.HasSuffix(path, ".kdl") {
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

// parseKDL parses one KDL version 2 file. A syntax error is returned as a
// problem with its position.
func parseKDL(path string, src []byte) (*kdl.Document, []diag.Problem, error) {
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		var perr *kdl.Error
		if errors.As(err, &perr) {
			return nil, []diag.Problem{{
				Loc:      diag.Loc{File: path, Line: perr.Pos.Line, Col: perr.Pos.Column},
				Severity: diag.Error, Code: "syntax",
				Msg: perr.Msg + " (the sources are KDL version 2)",
			}}, nil
		}
		return nil, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc, nil, nil
}
