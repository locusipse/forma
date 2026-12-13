package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/validate"
)

// pickTarget returns the one target a command works on.
func pickTarget(s *project.System, name string) (*intent.Target, error) {
	if name != "" {
		if t := s.Target(name); t != nil {
			return t, nil
		}
		return nil, fmt.Errorf("no target %q", name)
	}
	if len(s.Targets) == 1 {
		return s.Targets[0], nil
	}
	var names []string
	for _, t := range s.Targets {
		names = append(names, t.Name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no target profile: give one with --target <file>")
	}
	return nil, fmt.Errorf("the system has %d targets (%s): choose one with --for <name>", len(names), strings.Join(names, ", "))
}

// systemRoot is the folder generated files go under: the system's folder,
// or the parent of the map's folder when the map was given with --map.
func systemRoot(s *project.System) string {
	if s.Dir != "" {
		return s.Dir
	}
	if len(s.MapFiles) > 0 {
		return filepath.Dir(filepath.Dir(s.MapFiles[0]))
	}
	return "."
}

// PartitionFile is where the partition of one target is written.
func partitionFile(s *project.System, target string) string {
	return filepath.Join(systemRoot(s), "partition", target+".kdl")
}

// loadOne loads a project of one system and refuses it if it has errors.
func loadOne(src *sourceFlags, pos []string, out, errw io.Writer) (*project.System, int) {
	p, problems, err := src.load(pos)
	if err != nil {
		return nil, fail(errw, err)
	}
	if validate.HasErrors(problems) {
		for _, pr := range problems {
			fmt.Fprintln(errw, pr)
		}
		fmt.Fprintln(errw, "forma: the sources do not validate; fix them first")
		return nil, ExitProblems
	}
	if len(p.Systems) != 1 {
		return nil, fail(errw, fmt.Errorf("this command works on one system; give its folder"))
	}
	return p.Systems[0], -1
}

func runPartition(args []string, out, errw io.Writer) int {
	fs := newFlags("partition", "[dir]", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	forName := fs.String("for", "", "the target to partition, when the system has several")
	outFile := fs.String("out", "", "the partition file (default: <system>/partition/<target>.kdl)")
	check := fs.Bool("check", false, "write nothing; exit 1 if the partition file is missing or out of date")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	s, code := loadOne(&src, pos, out, errw)
	if s == nil {
		return code
	}
	t, err := pickTarget(s, *forName)
	if err != nil {
		return fail(errw, err)
	}
	p, err := partition.Build(s.Map, t)
	if err != nil {
		return fail(errw, err)
	}
	path := *outFile
	if path == "" {
		path = partitionFile(s, t.Name)
	}
	problems, err := p.MergeCases(path)
	if err != nil {
		return fail(errw, err)
	}
	header := partition.Header(rel(path, filepath.Dir(s.MapFiles[0])), rel(path, t.File))
	data := p.Encode(header)
	if *check {
		old, err := os.ReadFile(path)
		if err != nil || string(old) != string(data) {
			fmt.Fprintf(out, "%s is missing or out of date\n", path)
			return ExitProblems
		}
		fmt.Fprintf(out, "%s is up to date\n", path)
		return ExitOK
	}
	if err := atomicfile.Write(path, data); err != nil {
		return fail(errw, err)
	}
	prompts := strings.TrimSuffix(path, ".kdl") + ".prompts"
	if err := os.RemoveAll(prompts); err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "wrote %s: %d units for target %s\n", path, len(p.Units), t.Name)
	for i, u := range p.Units {
		status := u.CaseStatus
		if status == "none" {
			status = "no rules to case"
		}
		fmt.Fprintf(out, "%3d  %-24s %-8s %s\n", i+1, u.Name, u.Domain, status)
	}
	pending := p.PendingUnits()
	for _, u := range pending {
		file := filepath.Join(prompts, strings.ReplaceAll(u.Name, "/", "--")+".md")
		if err := atomicfile.Write(file, []byte(p.Prompt(u, s.Map.System, partition.CasesFile(path, u.Name)))); err != nil {
			return fail(errw, err)
		}
	}
	if len(pending) > 0 {
		fmt.Fprintf(out, "%d %s need cases from the case writer: prompt bundles in %s\n", len(pending), plural(len(pending), "unit", "units"), prompts)
	}
	for _, pr := range problems {
		fmt.Fprintln(out, pr)
	}
	if validate.HasErrors(problems) {
		return ExitProblems
	}
	return ExitOK
}

// rel writes target relative to the folder of from, for headers that do
// not depend on where the command ran.
func rel(from, target string) string {
	r, err := filepath.Rel(filepath.Dir(from), target)
	if err != nil {
		return target
	}
	return r
}
