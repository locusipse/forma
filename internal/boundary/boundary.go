// Package boundary checks a source tree against an intent map and one
// target: no file may import across a boundary the map does not declare,
// and no frozen interface may change.
package boundary

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/digest"
	"github.com/locusipse/forma/internal/intent"
)

// TermsDomain names the target's folder of shared terms. Every domain may
// use it, and it uses nothing.
const TermsDomain = "(terms)"

// Finding is one violation in the code.
type Finding struct {
	Loc  intent.Loc
	Code string
	Msg  string
}

func (f Finding) String() string { return fmt.Sprintf("%s: error: %s [%s]", f.Loc, f.Msg, f.Code) }

// Edge is one import between two domains, declared or not.
type Edge struct {
	From, To string
	Declared bool
	Count    int
}

// Layout maps files to domains by the target's paths. A path ending in /,
// or with no extension, is a folder; any other is one file.
type Layout struct {
	paths []layoutPath
}

type layoutPath struct {
	path, domain string
	folder       bool
}

// NewLayout reads the target's placements and terms path.
func NewLayout(t *intent.Target) *Layout {
	l := &Layout{}
	add := func(p, domain string) {
		p = filepath.ToSlash(p)
		clean := filepath.ToSlash(filepath.Clean(p))
		if strings.HasSuffix(p, "/") || filepath.Ext(clean) == "" {
			l.paths = append(l.paths, layoutPath{strings.TrimSuffix(clean, "/") + "/", domain, true})
		} else {
			l.paths = append(l.paths, layoutPath{clean, domain, false})
		}
	}
	for _, p := range t.Placements {
		if p.Path != "" {
			add(p.Path, p.Domain.Name)
		}
	}
	if t.TermsPath != "" {
		add(t.TermsPath, TermsDomain)
	}
	sort.SliceStable(l.paths, func(i, j int) bool { return len(l.paths[i].path) > len(l.paths[j].path) })
	return l
}

// Domain returns the domain a file or folder lies in, or "".
func (l *Layout) Domain(file string) string {
	file = filepath.ToSlash(file)
	for _, p := range l.paths {
		if p.folder && (strings.HasPrefix(file+"/", p.path) || strings.HasPrefix(file, p.path)) {
			return p.domain
		}
		if !p.folder && file == p.path {
			return p.domain
		}
	}
	return ""
}

// Result is what one check found.
type Result struct {
	Findings []Finding
	Edges    []Edge
	Frozen   map[string]string // interface -> surface hash, as found now
}

// Check reads the imports of the tree and the surfaces of the frozen
// interfaces' domains. snapshot holds the surfaces recorded earlier, by
// interface; an interface missing from it is recorded, not compared.
func Check(m *intent.Map, t *intent.Target, tree *code.Tree, snapshot map[string]string) *Result {
	s := m.System
	l := NewLayout(t)
	unitOf := map[string]string{}
	for _, p := range t.Placements {
		unitOf[p.Domain.Name] = p.Unit
	}
	transport := map[[2]string]string{}
	for _, c := range t.Crossings {
		transport[[2]string{c.From.Name, c.To.Name}] = c.Transport
	}
	res := &Result{Frozen: map[string]string{}}
	edges := map[[2]string]*Edge{}
	for _, imp := range tree.Imports {
		if imp.Target == "" {
			continue
		}
		from, to := l.Domain(imp.File), l.Domain(imp.Target)
		if from == "" || to == "" || from == to {
			continue
		}
		loc := intent.Loc{File: filepath.ToSlash(filepath.Join(tree.Root, imp.File)), Line: imp.Line, Col: imp.Col}
		declared := true
		switch {
		case to == TermsDomain:
		case from == TermsDomain:
			declared = false
			res.Findings = append(res.Findings, Finding{loc, "terms-use", fmt.Sprintf("the shared terms import %s from %s: terms use nothing", imp.Spec, to)})
		case unitOf[from] != unitOf[to]:
			// units meet over a crossing's transport, never by an import
			declared = false
			msg := fmt.Sprintf("%s in domain %s (unit %s) imports %s from domain %s (unit %s): units meet only over a crossing", imp.File, from, unitOf[from], imp.Spec, to, unitOf[to])
			if tr := transport[[2]string{from, to}]; tr != "" {
				msg += ", here " + tr
			}
			res.Findings = append(res.Findings, Finding{loc, "cross-unit-import", msg})
		default:
			d := s.Domain(from)
			if d == nil || !d.UsesDomain(to) {
				declared = false
				res.Findings = append(res.Findings, Finding{loc, "undeclared-import",
					fmt.Sprintf("%s in domain %s imports %s from domain %s, and %s has no uses line for %s", imp.File, from, imp.Spec, to, from, to)})
			}
		}
		key := [2]string{from, to}
		if edges[key] == nil {
			edges[key] = &Edge{From: from, To: to, Declared: declared}
		}
		edges[key].Count++
		edges[key].Declared = edges[key].Declared && declared
	}
	for _, e := range edges {
		res.Edges = append(res.Edges, *e)
	}
	sort.Slice(res.Edges, func(i, j int) bool {
		if res.Edges[i].From != res.Edges[j].From {
			return res.Edges[i].From < res.Edges[j].From
		}
		return res.Edges[i].To < res.Edges[j].To
	})
	for _, iface := range Frozen(m, t) {
		path := t.Path(iface.Domain)
		if path == "" {
			continue
		}
		surface := tree.Surface(path)
		old, recorded := snapshot[iface.Name]
		if surface == "" && !recorded {
			continue // nothing built there yet: nothing to freeze
		}
		sum := digest.Bytes([]byte(surface))
		res.Frozen[iface.Name] = sum
		if recorded && old != sum {
			res.Findings = append(res.Findings, Finding{intent.Loc{File: filepath.ToSlash(filepath.Join(tree.Root, path)), Line: 1, Col: 1}, "frozen-changed",
				fmt.Sprintf("the public surface of %s, in %s, changed, and %s is frozen", iface.Domain, path, iface.Name)})
		}
	}
	return res
}

// Frozen lists the interfaces an active feature freezes.
func Frozen(m *intent.Map, t *intent.Target) []intent.Interface {
	names := map[string]bool{}
	for _, f := range append(append([]*intent.Feature{}, m.Features...), t.Features...) {
		if f.Parked {
			continue
		}
		for _, fr := range f.Frozen {
			names[fr.Name] = true
		}
	}
	var out []intent.Interface
	for _, d := range m.System.Domains {
		for _, it := range d.Interfaces {
			if names[it.Name] {
				out = append(out, it)
			}
		}
	}
	return out
}

// ReadSnapshot reads a frozen-surface snapshot; a missing file is empty.
func ReadSnapshot(path string) (map[string]string, error) {
	out := map[string]string{}
	src, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, root := range kdl.Active(doc.Nodes) {
		for _, n := range kdl.Active(root.ChildNodes()) {
			if n.Name == "surface" && len(n.Args()) > 0 {
				v, _ := n.Prop("sha256")
				out[n.Args()[0].Str()] = v.Str()
			}
		}
	}
	return out, nil
}

// EncodeSnapshot writes the frozen surfaces as KDL.
func EncodeSnapshot(target string, frozen map[string]string) []byte {
	doc := &kdl.Document{Version: kdl.V2, QuoteStrings: true}
	root := kdl.NewNode("frozen")
	root.SetProp("target", kdl.NewString(target))
	var names []string
	for n := range frozen {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c := kdl.NewNode("surface")
		c.AddArg(kdl.NewString(n))
		c.SetProp("sha256", kdl.NewString(frozen[n]))
		root.AddChild(c)
	}
	doc.Nodes = append(doc.Nodes, root)
	return append([]byte("// Written by forma check: the public surface of each frozen interface. Do not edit.\n\n"), doc.Bytes()...)
}
