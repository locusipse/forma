package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/boundary"
	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/diagram"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/status"
)

// frozenFile is where check keeps the public surface of each frozen
// interface for one target.
func frozenFile(s *project.System, target string) string {
	return filepath.Join(systemRoot(s), "partition", target+".frozen.kdl")
}

// scanTarget reads the target's tree with a reader for its language, or,
// for a target of several units, for each unit's language.
func scanTarget(t *intent.Target, src string) (*code.Tree, error) {
	type named struct{ who, language string }
	var want []named
	if t.Language != "" {
		want = append(want, named{"target " + t.Name, t.Language})
	}
	for _, u := range t.Units {
		want = append(want, named{"unit " + u.Name + " of target " + t.Name, u.Language})
	}
	var langs []code.Lang
	seen := map[code.Lang]bool{}
	for _, w := range want {
		lang, ok := code.ForLanguage(w.language)
		if !ok {
			return nil, fmt.Errorf("no reader for %s's language %q: forma reads C, C++, TypeScript and Go", w.who, w.language)
		}
		if !seen[lang] {
			seen[lang] = true
			langs = append(langs, lang)
		}
	}
	if len(langs) == 0 {
		return nil, fmt.Errorf("target %s names no language", t.Name)
	}
	return code.Scan(src, langs...)
}

func runCheck(args []string, out, errw io.Writer) int {
	fs := newFlags("check", "[dir] [--code <folder>]", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	forName := fs.String("for", "", "the target, when the system has several")
	codeDir := fs.String("code", "", "the root of the source tree the paths are relative to (an intent map: required; a graph: the project folder)")
	freeze := fs.Bool("freeze", false, "record the current surface of every frozen interface, replacing what was recorded")
	asJSON := fs.Bool("json", false, "print the findings and import edges as JSON")
	pos, rc, ok := parse(fs, args)
	if !ok {
		return rc
	}
	if root, ok := graphProjectRoot(pos); ok {
		return runStructureCheck(fs, root, *codeDir, *asJSON, out, errw)
	}
	if *codeDir == "" {
		return fail(errw, fmt.Errorf("give the source tree with --code <folder>"))
	}
	s, rc := loadOne(&src, pos, out, errw)
	if s == nil {
		return rc
	}
	t, err := pickTarget(s, *forName)
	if err != nil {
		return fail(errw, err)
	}
	tree, err := scanTarget(t, *codeDir)
	if err != nil {
		return fail(errw, err)
	}
	snapPath := frozenFile(s, t.Name)
	snap, err := boundary.ReadSnapshot(snapPath)
	if err != nil {
		return fail(errw, err)
	}
	if *freeze {
		snap = map[string]string{}
	}
	res := boundary.Check(s.Map, t, tree, snap)
	recorded := 0
	for name, sum := range res.Frozen {
		if _, ok := snap[name]; !ok {
			snap[name] = sum
			recorded++
		}
	}
	if recorded > 0 {
		if err := atomicfile.Write(snapPath, boundary.EncodeSnapshot(t.Name, snap)); err != nil {
			return fail(errw, err)
		}
	}
	if *asJSON {
		type finding struct {
			File string `json:"file"`
			Line int    `json:"line"`
			Col  int    `json:"column"`
			Code string `json:"code"`
			Msg  string `json:"message"`
		}
		var fs []finding
		for _, f := range res.Findings {
			fs = append(fs, finding{f.Loc.File, f.Loc.Line, f.Loc.Col, f.Code, f.Msg})
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.Encode(struct {
			Findings []finding       `json:"findings"`
			Edges    []boundary.Edge `json:"edges"`
		}{fs, res.Edges})
	} else {
		for _, f := range res.Findings {
			fmt.Fprintln(out, f)
		}
		fmt.Fprintf(out, "%d %s in %d files for target %s\n", len(res.Findings), plural(len(res.Findings), "finding", "findings"), len(tree.Files), t.Name)
		if recorded > 0 {
			fmt.Fprintf(out, "recorded the surface of %d frozen %s in %s\n", recorded, plural(recorded, "interface", "interfaces"), snapPath)
		}
	}
	if len(res.Findings) > 0 {
		return ExitProblems
	}
	return ExitOK
}

func runDiagram(args []string, out, errw io.Writer) int {
	fs := newFlags("diagram", "[dir] [node]", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	kind := fs.String("of", "domains", "domains or features")
	format := fs.String("format", "mermaid", "mermaid or dot")
	forName := fs.String("for", "", "the target: its features are drawn, and with --code its imports")
	codeDir := fs.String("code", "", "overlay the imports found in this source tree on the domain graph")
	outFile := fs.String("out", "", "write the architecture graph's diagram to this file instead of standard output")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if root, node, graph := graphDiagramArgs(pos); graph {
		return runGraphDiagram(root, node, *format, *outFile, diagramIntentFlags(fs), out, errw)
	}
	if *outFile != "" {
		return fail(errw, fmt.Errorf("--out is for the architecture graph's diagram, not an intent map's"))
	}
	if *format != "mermaid" && *format != "dot" {
		return fail(errw, fmt.Errorf("--format is mermaid or dot, not %q", *format))
	}
	s, code := loadOne(&src, pos, out, errw)
	if s == nil {
		return code
	}
	var t *intent.Target
	if *forName != "" || *codeDir != "" {
		var err error
		if t, err = pickTarget(s, *forName); err != nil {
			return fail(errw, err)
		}
	}
	switch *kind {
	case "domains":
		var overlay []boundary.Edge
		if *codeDir != "" {
			tree, err := scanTarget(t, *codeDir)
			if err != nil {
				return fail(errw, err)
			}
			overlay = boundary.Check(s.Map, t, tree, nil).Edges
		}
		fmt.Fprint(out, diagram.Domains(s.Map, diagram.Format(*format), overlay))
	case "features":
		fmt.Fprint(out, diagram.Features(s.Map, t, diagram.Format(*format)))
	default:
		return fail(errw, fmt.Errorf("--of is domains or features, not %q", *kind))
	}
	return ExitOK
}

// diagramIntentFlags lists the flags of the intent map's diagram that were set.
func diagramIntentFlags(fs *flag.FlagSet) []string {
	var set []string
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "of", "for", "code", "map", "target", "atlas":
			set = append(set, f.Name)
		}
	})
	return set
}

func runStatus(args []string, out, errw io.Writer) int {
	fs := newFlags("status", "[dir]", errw)
	var src sourceFlags
	addSourceFlags(fs, &src)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	s, code := loadOne(&src, pos, out, errw)
	if s == nil {
		return code
	}
	r, err := status.Check(systemRoot(s), s.Map, s.Targets)
	if err != nil {
		return fail(errw, err)
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.Encode(r)
	} else if len(r.Items) == 0 {
		fmt.Fprintln(out, "everything generated is up to date")
	} else {
		for _, it := range r.Items {
			where := it.Target
			if it.Shape != "" {
				where += " " + it.Shape
			}
			what := it.Unit
			if it.Slot != "" {
				what += " " + it.Slot
			}
			if it.File != "" {
				what = it.File
			}
			fmt.Fprintf(out, "%-16s %-24s %s\n", it.Kind, where, what)
		}
	}
	if r.OutOfDate() {
		return ExitProblems
	}
	return ExitOK
}
