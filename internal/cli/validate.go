package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/validate"
)

// sourceFlags are the flags every command that reads sources takes.
type sourceFlags struct {
	mapDir  string
	targets multi
	atlas   string
}

func addSourceFlags(fs *flag.FlagSet, s *sourceFlags) {
	fs.StringVar(&s.mapDir, "map", "", "the folder of the intent map's files (default: <dir>/intent)")
	fs.Var(&s.targets, "target", "a target profile file; repeat for several (default: <dir>/targets/*.kdl)")
	fs.StringVar(&s.atlas, "atlas", "", "the atlas file (default: <dir>/atlas.kdl, if it exists)")
}

func (s *sourceFlags) args(pos []string) (project.Args, error) {
	a := project.Args{MapDir: s.mapDir, Targets: s.targets, Atlas: s.atlas}
	switch len(pos) {
	case 0:
	case 1:
		a.Dir = pos[0]
	default:
		return a, fmt.Errorf("give one folder, not %d", len(pos))
	}
	return a, nil
}

// load finds and reads a project, and validates it.
func (s *sourceFlags) load(pos []string) (*project.Project, []intent.Problem, error) {
	a, err := s.args(pos)
	if err != nil {
		return nil, nil, err
	}
	p, err := project.Find(a)
	if err != nil {
		return nil, nil, err
	}
	problems, err := p.Load()
	return p, problems, err
}

type jsonProblem struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type jsonParked struct {
	Feature string `json:"feature"`
	Target  string `json:"target,omitempty"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

func runValidate(args []string, out, errw io.Writer) int {
	fs := newFlags("validate", "[dir]", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	asJSON := fs.Bool("json", false, "write the result as JSON")
	watch := fs.Bool("watch", false, "check again whenever a source file changes")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if *watch {
		return watchValidate(&src, pos, out, errw)
	}
	return validateOnce(&src, pos, *asJSON, out, errw)
}

func validateOnce(src *sourceFlags, pos []string, asJSON bool, out, errw io.Writer) int {
	p, problems, err := src.load(pos)
	if err != nil {
		return fail(errw, err)
	}
	fresh, err := checkPartitions(p)
	if err != nil {
		return fail(errw, err)
	}
	problems = append(problems, fresh...)
	validate.Sort(problems)
	var parked []*intent.Feature
	for _, s := range p.Systems {
		parked = append(parked, s.Parked()...)
	}
	if asJSON {
		res := struct {
			Problems []jsonProblem `json:"problems"`
			Parked   []jsonParked  `json:"parked"`
			OK       bool          `json:"ok"`
		}{Problems: []jsonProblem{}, Parked: []jsonParked{}, OK: !validate.HasErrors(problems)}
		for _, pr := range problems {
			res.Problems = append(res.Problems, jsonProblem{pr.Loc.File, pr.Loc.Line, pr.Loc.Col, string(pr.Severity), pr.Code, pr.Msg})
		}
		for _, f := range parked {
			res.Parked = append(res.Parked, jsonParked{f.Name, f.Target, f.Loc.File, f.Loc.Line, f.Loc.Col})
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			return fail(errw, err)
		}
	} else {
		errors, warnings := 0, 0
		for _, pr := range problems {
			fmt.Fprintln(out, pr)
			if pr.Severity == intent.Error {
				errors++
			} else {
				warnings++
			}
		}
		for _, f := range parked {
			where := "the map"
			if f.Target != "" {
				where = "target " + f.Target
			}
			fmt.Fprintf(out, "%s: parked: feature %q in %s\n", f.Loc, f.Name, where)
		}
		fmt.Fprintf(out, "%d %s, %d %s, %d parked %s in %d %s\n",
			errors, plural(errors, "error", "errors"), warnings, plural(warnings, "warning", "warnings"),
			len(parked), plural(len(parked), "feature", "features"), len(p.Files()), plural(len(p.Files()), "file", "files"))
	}
	if validate.HasErrors(problems) {
		return ExitProblems
	}
	return ExitOK
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// watchValidate checks again whenever a source file's content changes.
// It runs until the process is stopped.
func watchValidate(src *sourceFlags, pos []string, out, errw io.Writer) int {
	var last []byte
	for {
		a, err := src.args(pos)
		if err != nil {
			return fail(errw, err)
		}
		p, err := project.Find(a)
		if err != nil {
			return fail(errw, err)
		}
		var snap bytes.Buffer
		for _, f := range p.Files() {
			b, _ := os.ReadFile(f)
			fmt.Fprintf(&snap, "%s\x00%s\x00", f, b)
		}
		if !bytes.Equal(snap.Bytes(), last) {
			last = snap.Bytes()
			fmt.Fprintf(out, "-- %s\n", time.Now().Format("15:04:05"))
			validateOnce(src, pos, false, out, errw)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// checkPartitions reports partition files whose inputs have changed.
func checkPartitions(p *project.Project) ([]intent.Problem, error) {
	var out []intent.Problem
	for _, s := range p.Systems {
		if s.Map == nil || s.Map.System == nil {
			continue
		}
		files, err := intent.KDLFiles(filepath.Join(systemRoot(s), "partition"))
		if err != nil {
			continue // no partition folder
		}
		for _, f := range files {
			ps, err := partition.CheckFresh(f, s.Map, s.Targets)
			if err != nil {
				return nil, err
			}
			out = append(out, ps...)
		}
	}
	return out, nil
}
