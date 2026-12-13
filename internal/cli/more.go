package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/boundary"
	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/diff"
	"github.com/locusipse/forma/internal/extract"
	"github.com/locusipse/forma/internal/graph"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/score"
	"github.com/locusipse/forma/internal/status"
	"github.com/locusipse/forma/internal/trace"
)

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func runGraph(args []string, out, errw io.Writer) int {
	fs := newFlags("graph", "[dir]", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	outFile := fs.String("out", "", "write the JSON to this file instead of standard output")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	p, problems, err := src.load(pos)
	if err != nil {
		return fail(errw, err)
	}
	var maps []*intent.Map
	var targets [][]*intent.Target
	var states []map[string]map[string]string
	for _, s := range p.Systems {
		if s.Map == nil || s.Map.System == nil {
			continue
		}
		maps = append(maps, s.Map)
		targets = append(targets, s.Targets)
		st := map[string]map[string]string{}
		if r, err := status.Check(systemRoot(s), s.Map, s.Targets); err == nil {
			st = r.Units
		}
		states = append(states, st)
	}
	doc, err := graph.Build(maps, targets, states, problems)
	if err != nil {
		return fail(errw, err)
	}
	if *outFile == "" {
		writeJSON(out, doc)
		return ExitOK
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	if err := atomicfile.Write(*outFile, append(b, '\n')); err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "wrote %s: %d %s\n", *outFile, len(doc.Systems), plural(len(doc.Systems), "system", "systems"))
	return ExitOK
}

func runTrace(args []string, out, errw io.Writer) int {
	fs := newFlags("trace", "[dir] [rule id ...] | --missing", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	codeDir := fs.String("code", "", "search the test files under this folder for the rule ids")
	missing := fs.Bool("missing", false, "list the rules no test names; exit 1 if there are any")
	asJSON := fs.Bool("json", false, "print the traces as JSON")
	forName := fs.String("for", "", "only the rules of this target: the map's and that target's own features")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	// the first positional is a folder only if it is one
	var ids []string
	if len(pos) > 0 {
		if st, err := os.Stat(pos[0]); err != nil || !st.IsDir() {
			ids, pos = pos, nil
		} else {
			ids, pos = pos[1:], pos[:1]
		}
	}
	if len(ids) == 0 && !*missing {
		return fail(errw, fmt.Errorf("give a rule id to trace, or --missing"))
	}
	s, code := loadOne(&src, pos, out, errw)
	if s == nil {
		return code
	}
	targets := s.Targets
	if *forName != "" {
		t, err := pickTarget(s, *forName)
		if err != nil {
			return fail(errw, err)
		}
		targets = []*intent.Target{t}
	}
	rules := trace.Rules(s.Map, targets)
	var all []string
	byID := map[string]intent.Rule{}
	for _, r := range rules {
		all = append(all, r.ID)
		byID[r.ID] = r
	}
	parts := map[string]*partition.Partition{}
	for _, t := range targets {
		p, err := partition.Build(s.Map, t)
		if err != nil {
			return fail(errw, err)
		}
		parts[t.Name] = p
	}
	specDir := filepath.Join(systemRoot(s), "specs")
	if _, err := os.Stat(specDir); err != nil {
		specDir = ""
	}
	ix, err := trace.NewIndex(specDir, *codeDir, all)
	if err != nil {
		return fail(errw, err)
	}
	if *missing {
		var none []trace.Trace
		for _, r := range rules {
			if tr := trace.Follow(r, parts, ix); len(tr.Tests) == 0 {
				none = append(none, tr)
			}
		}
		if *asJSON {
			if none == nil {
				none = []trace.Trace{}
			}
			writeJSON(out, none)
		} else {
			for _, tr := range none {
				fmt.Fprintf(out, "%s: %s %s %q\n", tr.Rule.Loc, tr.ID, tr.Kind, tr.Text)
			}
			fmt.Fprintf(out, "%d of %d rules have no test that names them\n", len(none), len(rules))
		}
		if len(none) > 0 {
			return ExitProblems
		}
		return ExitOK
	}
	var traces []trace.Trace
	for _, id := range ids {
		r, ok := byID[id]
		if !ok {
			return fail(errw, fmt.Errorf("no active rule has the id %q", id))
		}
		traces = append(traces, trace.Follow(r, parts, ix))
	}
	if *asJSON {
		writeJSON(out, traces)
		return ExitOK
	}
	for i, tr := range traces {
		if i > 0 {
			fmt.Fprintln(out)
		}
		fmt.Fprintf(out, "%s %s %q\n  at %s\n", tr.ID, tr.Kind, tr.Text, tr.Rule.Loc)
		for _, t := range sortedTargets(tr.Units) {
			fmt.Fprintf(out, "  unit  %s: %s\n", t, strings.Join(tr.Units[t], ", "))
		}
		for _, h := range tr.Specs {
			fmt.Fprintf(out, "  spec  %s:%d\n", h.File, h.Line)
		}
		for _, h := range tr.Tests {
			fmt.Fprintf(out, "  test  %s:%d  %s\n", h.File, h.Line, h.Text)
		}
		if len(tr.Tests) == 0 {
			fmt.Fprintln(out, "  no test names it")
		}
	}
	return ExitOK
}

func sortedTargets(m map[string][]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// mapAt loads the map of a system as it was at a git revision, by copying
// its files out of git into a temporary folder.
func mapAt(s *project.System, rev string) (*intent.Map, func(), error) {
	if len(s.MapFiles) == 0 {
		return nil, nil, fmt.Errorf("no map files")
	}
	dir := filepath.Dir(s.MapFiles[0])
	top, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil, nil, fmt.Errorf("%s is not in a git repository", dir)
	}
	root := strings.TrimSpace(string(top))
	absDir, _ := filepath.Abs(dir)
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		realDir = absDir
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	relDir, err := filepath.Rel(realRoot, realDir)
	if err != nil {
		return nil, nil, err
	}
	list, err := exec.Command("git", "-C", root, "ls-tree", "-r", "--name-only", rev, "--", filepath.ToSlash(relDir)+"/").Output()
	if err != nil {
		return nil, nil, fmt.Errorf("git ls-tree %s: %w", rev, err)
	}
	tmp, err := os.MkdirTemp("", "forma-diff-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	var files []string
	for _, f := range strings.Fields(string(list)) {
		if !strings.HasSuffix(f, ".kdl") {
			continue
		}
		b, err := exec.Command("git", "-C", root, "show", rev+":"+f).Output()
		if err != nil {
			cleanup()
			return nil, nil, fmt.Errorf("git show %s:%s: %w", rev, f, err)
		}
		p := filepath.Join(tmp, filepath.Base(f))
		if err := os.WriteFile(p, b, 0o644); err != nil {
			cleanup()
			return nil, nil, err
		}
		files = append(files, p)
	}
	if len(files) == 0 {
		return nil, cleanup, nil // the map did not exist then: the empty map
	}
	m, problems, err := intent.LoadMap(files)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	for _, p := range problems {
		if p.Severity == intent.Error {
			cleanup()
			return nil, nil, fmt.Errorf("the map at %s does not load: %s", rev, p)
		}
	}
	return m, cleanup, nil
}

func runDiff(args []string, out, errw io.Writer) int {
	fs := newFlags("diff", "[dir] (--from <map folder> | --rev <git revision> | --empty)", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	from := fs.String("from", "", "the folder of the earlier map's files")
	rev := fs.String("rev", "", "the git revision of the earlier map")
	empty := fs.Bool("empty", false, "compare with the empty map")
	asJSON := fs.Bool("json", false, "print the changes as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	n := 0
	for _, set := range []bool{*from != "", *rev != "", *empty} {
		if set {
			n++
		}
	}
	if n != 1 {
		return fail(errw, fmt.Errorf("give exactly one of --from, --rev and --empty"))
	}
	s, code := loadOne(&src, pos, out, errw)
	if s == nil {
		return code
	}
	var old *intent.Map
	switch {
	case *from != "":
		files, err := intent.KDLFiles(*from)
		if err != nil {
			return fail(errw, err)
		}
		m, problems, err := intent.LoadMap(files)
		if err != nil {
			return fail(errw, err)
		}
		for _, p := range problems {
			if p.Severity == intent.Error {
				return fail(errw, fmt.Errorf("the earlier map does not load: %s", p))
			}
		}
		old = m
	case *rev != "":
		m, cleanup, err := mapAt(s, *rev)
		if err != nil {
			return fail(errw, err)
		}
		defer cleanup()
		old = m
	}
	res := diff.Compare(old, s.Map)
	var parts []*partition.Partition
	for _, t := range s.Targets {
		p, err := partition.Build(s.Map, t)
		if err != nil {
			return fail(errw, err)
		}
		parts = append(parts, p)
	}
	res.Impact(parts)
	if *asJSON {
		writeJSON(out, res)
		return ExitOK
	}
	for _, c := range res.Changes {
		line := fmt.Sprintf("%-8s %-9s %s", c.Kind, c.Node, c.Name)
		if c.Detail != "" {
			line += ": " + c.Detail
		}
		fmt.Fprintf(out, "%s  [%s]\n", line, c.Bump)
	}
	fmt.Fprintf(out, "%d %s; the version moves by at least a %s\n", len(res.Changes), plural(len(res.Changes), "change", "changes"), res.Bump)
	for _, t := range sortedTargets(res.Units) {
		if len(res.Units[t]) > 0 {
			fmt.Fprintf(out, "units to regenerate for %s: %s\n", t, strings.Join(res.Units[t], ", "))
		}
	}
	return ExitOK
}

func runExtract(args []string, out, errw io.Writer) int {
	fs := newFlags("extract", "--code <folder> --language <language> [--system <name>]", errw)
	codeDir := fs.String("code", "", "the source tree (required)")
	language := fs.String("language", "", "the language to read: C, TypeScript or Go (required)")
	system := fs.String("system", "", "the system's name (default: the folder's name)")
	under := fs.String("under", "", "the folder, inside the tree, whose subfolders are the domains (default: the tree's root)")
	target := fs.String("target", "", "a target profile whose layout places the domains, instead of one domain per folder")
	by := fs.String("by", "folder", "what a domain is: folder (each folder under --under) or file (each source file directly under it, for a flat tree)")
	outFile := fs.String("out", "", "write the draft map here instead of standard output")
	pos, rc, ok := parse(fs, args)
	if !ok {
		return rc
	}
	if len(pos) > 0 {
		return fail(errw, fmt.Errorf("extract takes no folder argument; give the tree with --code"))
	}
	if *codeDir == "" || *language == "" {
		return fail(errw, fmt.Errorf("give the tree with --code and its language with --language"))
	}
	lang, ok := code.ForLanguage(*language)
	if !ok {
		return fail(errw, fmt.Errorf("no reader for %q: forma reads C, TypeScript and Go", *language))
	}
	tree, err := code.Scan(*codeDir, lang)
	if err != nil {
		return fail(errw, err)
	}
	paths := map[string]string{}
	if *target != "" {
		t, problems, err := intent.LoadTarget(*target)
		if err != nil {
			return fail(errw, err)
		}
		for _, p := range problems {
			if p.Severity == intent.Error {
				return fail(errw, fmt.Errorf("%s", p))
			}
		}
		for _, p := range t.Placements {
			paths[p.Domain.Name] = p.Path
		}
	}
	name := *system
	if name == "" {
		abs, _ := filepath.Abs(*codeDir)
		name = filepath.Base(abs)
	}
	var mode extract.By
	switch *by {
	case "folder":
		mode = extract.ByFolder
	case "file":
		mode = extract.ByFile
	default:
		return fail(errw, fmt.Errorf("--by is folder or file, not %q", *by))
	}
	d := extract.Run(name, tree, paths, *under, mode)
	if len(d.Domains) == 0 {
		hint := ""
		if mode == extract.ByFolder {
			hint = "; for a flat tree, try --by file"
		}
		return fail(errw, fmt.Errorf("no domain found: no %s under %s holds %s files%s", *by, filepath.Join(*codeDir, *under), *language, hint))
	}
	data := d.Encode(*codeDir)
	if *outFile == "" {
		out.Write(data)
	} else if err := atomicfile.Write(*outFile, data); err != nil {
		return fail(errw, err)
	}
	report := errw
	if *outFile != "" {
		report = out
	}
	fmt.Fprintf(report, "drafted %d %s on %d %s from %d files", len(d.Domains), plural(len(d.Domains), "domain", "domains"), d.Levels, plural(d.Levels, "level", "levels"), len(tree.Files))
	if d.Unplaced > 0 {
		fmt.Fprintf(report, "; %d files under it are in no domain", d.Unplaced)
	}
	fmt.Fprintln(report)
	for _, c := range d.Cycles {
		fmt.Fprintf(report, "finding: %s import each other\n", strings.Join(c, ", "))
	}
	if len(paths) == 0 {
		fmt.Fprint(report, "the target's layout for these domains:\n"+d.Layout())
	}
	return ExitOK
}

type runSpec struct {
	name, code, results string
	tokens              int64
	seconds             float64
}

func parseRun(s string, i int) (runSpec, error) {
	r := runSpec{name: fmt.Sprintf("run %d", i+1), tokens: -1, seconds: -1}
	for _, kv := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return r, fmt.Errorf("--run %q: write key=value pairs separated by commas", s)
		}
		var err error
		switch k {
		case "name":
			r.name = v
		case "code":
			r.code = v
		case "results":
			r.results = v
		case "tokens":
			r.tokens, err = strconv.ParseInt(v, 10, 64)
		case "seconds":
			r.seconds, err = strconv.ParseFloat(v, 64)
		default:
			return r, fmt.Errorf("--run: unknown key %q (name, code, results, tokens, seconds)", k)
		}
		if err != nil {
			return r, fmt.Errorf("--run %s=%s: %w", k, v, err)
		}
	}
	if r.code == "" || r.results == "" {
		return r, fmt.Errorf("--run %q: give code=<folder> and results=<JUnit XML file>", s)
	}
	return r, nil
}

func runScore(args []string, out, errw io.Writer) int {
	fs := newFlags("score", "[dir] --shape <name> --run code=<folder>,results=<junit.xml>[,tokens=N][,seconds=S] ...", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	forName := fs.String("for", "", "the target, when the system has several")
	shapeName := fs.String("shape", "", "the shape whose projection was built (required)")
	var runs multi
	fs.Var(&runs, "run", "one build: code=<folder>,results=<JUnit XML>, and optionally tokens=N, seconds=S, name=<label>; repeat for each run")
	asJSON := fs.Bool("json", false, "print the measures as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if *shapeName == "" || len(runs) == 0 {
		return fail(errw, fmt.Errorf("give the shape with --shape and at least one --run"))
	}
	s, code := loadOne(&src, pos, out, errw)
	if s == nil {
		return code
	}
	t, err := pickTarget(s, *forName)
	if err != nil {
		return fail(errw, err)
	}
	specDir := filepath.Join(systemRoot(s), "specs", t.Name, filepath.Base(*shapeName))
	files, err := status.LockFiles(filepath.Join(specDir, "forma.lock"))
	if err != nil {
		return fail(errw, fmt.Errorf("no projection of %s for %s: %w", *shapeName, t.Name, err))
	}
	lines, err := score.SpecLines(specDir, files)
	if err != nil {
		return fail(errw, err)
	}
	snap, err := boundary.ReadSnapshot(frozenFile(s, t.Name))
	if err != nil {
		return fail(errw, err)
	}
	rules := trace.Rules(s.Map, []*intent.Target{t})
	var results []score.Run
	for i, spec := range runs {
		rs, err := parseRun(spec, i)
		if err != nil {
			return fail(errw, err)
		}
		f, err := os.Open(rs.results)
		if err != nil {
			return fail(errw, err)
		}
		cases, err := score.ReadJUnit(f)
		f.Close()
		if err != nil {
			return fail(errw, fmt.Errorf("%s: %w", rs.results, err))
		}
		tree, err := scanTarget(t, rs.code)
		if err != nil {
			return fail(errw, err)
		}
		chk := boundary.Check(s.Map, t, tree, snap)
		r := score.Run{Name: rs.name, SpecLines: lines, Tokens: rs.tokens, Seconds: rs.seconds, Missing: []string{}}
		for _, x := range chk.Findings {
			if x.Code == "frozen-changed" {
				r.Frozen++
			} else {
				r.Violations++
			}
		}
		for _, x := range rules {
			if score.Must(x) {
				r.MustRules++
			}
		}
		var missing []string
		r.Passing, missing = score.Passing(rules, cases)
		if missing != nil {
			r.Missing = missing
		}
		if r.MustRules > 0 {
			r.Share = float64(r.Passing) / float64(r.MustRules)
		}
		results = append(results, r)
	}
	spreads := score.Spreads(results)
	if *asJSON {
		if spreads == nil {
			spreads = []score.Spread{}
		}
		writeJSON(out, struct {
			Target string         `json:"target"`
			Shape  string         `json:"shape"`
			Runs   []score.Run    `json:"runs"`
			Spread []score.Spread `json:"spread"`
		}{t.Name, *shapeName, results, spreads})
		return ExitOK
	}
	fmt.Fprintf(out, "%-12s %-14s %-10s %-7s %-10s %-10s %s\n", "run", "must passing", "boundary", "frozen", "spec lines", "tokens", "seconds")
	for _, r := range results {
		tok, sec := "-", "-"
		if r.Tokens >= 0 {
			tok = strconv.FormatInt(r.Tokens, 10)
		}
		if r.Seconds >= 0 {
			sec = strconv.FormatFloat(r.Seconds, 'f', -1, 64)
		}
		fmt.Fprintf(out, "%-12s %-14s %-10d %-7d %-10d %-10s %s\n", r.Name, fmt.Sprintf("%d/%d %.0f%%", r.Passing, r.MustRules, 100*r.Share), r.Violations, r.Frozen, r.SpecLines, tok, sec)
	}
	if len(results) > 1 {
		fmt.Fprintln(out, "\nspread across runs")
		for _, sp := range spreads {
			fmt.Fprintf(out, "%-20s min %-10.4g max %-10.4g mean %-10.4g stddev %.4g\n", sp.Measure, sp.Min, sp.Max, sp.Mean, sp.StdDev)
		}
	} else if len(results[0].Missing) > 0 {
		fmt.Fprintf(out, "must rules with no passing test: %s\n", strings.Join(results[0].Missing, ", "))
	}
	return ExitOK
}
