package cli

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/projection"
	"github.com/locusipse/forma/internal/shape"
)

// loadShape finds a shape by name among the shipped ones, or as a folder.
func loadShape(name string) (*shape.Shape, []intent.Problem, error) {
	var fsys fs.FS
	label := name
	if info, err := os.Stat(name); err == nil && info.IsDir() {
		fsys = os.DirFS(name)
	} else if sub, ok := forma.Shape(name); ok {
		fsys = sub
		label = "shape " + name
	} else {
		return nil, nil, fmt.Errorf("no shape %q: shipped shapes with a projection are %s, or give a shape folder", name, strings.Join(forma.Shapes(), ", "))
	}
	return shape.Load(fsys, label)
}

func runProject(args []string, out, errw io.Writer) int {
	fs := newFlags("project", "[dir]", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	forName := fs.String("for", "", "the target, when the system has several")
	shapeName := fs.String("shape", "", "a shipped shape (spec-kit, openspec) or a shape folder (required)")
	partFile := fs.String("partition", "", "the partition file (default: <system>/partition/<target>.kdl)")
	outDir := fs.String("out", "", "the folder for the specs (default: <system>/specs/<target>/<shape>)")
	change := fs.String("change", "initial", "the change name, for a shape with change grain")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if *shapeName == "" {
		return fail(errw, fmt.Errorf("give a shape with --shape"))
	}
	s, code := loadOne(&src, pos, out, errw)
	if s == nil {
		return code
	}
	if s.Map.Draft != nil {
		fmt.Fprintf(errw, "%s: the map is a draft; a person reviews it and removes the draft line before anything is projected\n", s.Map.Draft)
		return ExitProblems
	}
	t, err := pickTarget(s, *forName)
	if err != nil {
		return fail(errw, err)
	}
	sh, problems, err := loadShape(*shapeName)
	if err != nil {
		return fail(errw, err)
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(errw, p)
		}
		fmt.Fprintln(errw, "forma: the shape's manifest is not valid")
		return ExitProblems
	}
	path := *partFile
	if path == "" {
		path = partitionFile(s, t.Name)
	}
	stale, err := partition.CheckFresh(path, s.Map, s.Targets)
	if err != nil {
		if os.IsNotExist(err) || strings.Contains(err.Error(), "no such file") {
			return fail(errw, fmt.Errorf("no partition at %s: run forma partition and review it first", path))
		}
		return fail(errw, err)
	}
	if len(stale) > 0 {
		for _, p := range stale {
			fmt.Fprintln(errw, p)
		}
		return ExitProblems
	}
	p, err := partition.Build(s.Map, t)
	if err != nil {
		return fail(errw, err)
	}
	caseProblems, err := p.MergeCases(path)
	if err != nil {
		return fail(errw, err)
	}
	for _, pr := range caseProblems {
		fmt.Fprintln(errw, pr)
	}
	dir := *outDir
	if dir == "" {
		dir = filepath.Join(systemRoot(s), "specs", t.Name, sh.Name)
	}
	res, err := projection.Project(projection.Inputs{Map: s.Map, Others: s.Others, Target: t, Partition: p, Shape: sh, Out: dir, Change: *change})
	if err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "wrote %d files to %s in shape %s version %s, and %s\n", len(res.Files), dir, sh.Name, sh.Version, res.Lock)
	if n := len(p.PendingUnits()); n > 0 {
		fmt.Fprintf(out, "%d %s have no cases yet: run forma partition after the case writer\n", n, plural(n, "unit", "units"))
	}
	if n := len(res.Pending); n > 0 {
		fmt.Fprintf(out, "%d prose %s pending: prompt bundles in %s\n", n, plural(n, "slot is", "slots are"), filepath.Join(dir, ".forma", "prompts"))
	}
	return ExitOK
}
