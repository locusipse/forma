package arch

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/intent"
)

// PlacementFile is the file that says which files of the project belong to
// which node. It sits in the graph folder but is not a system's file and
// holds no nodes: Load does not read it, and LoadPlacement does.
const PlacementFile = "placement.kdl"

// Languages are the values of the language property of a place line.
var Languages = []string{"go", "c", "cpp", "ts", "js"}

// A Place is one valid `place` line: a node and the files it holds.
type Place struct {
	Node     *Node
	Path     string // as written
	Language string
	Loc      intent.Loc

	clean  string // slash-separated, no trailing slash; "" for the project folder
	folder bool
}

// A Placement is the valid place lines of graph/placement.kdl.
type Placement struct {
	File   string
	Places []*Place

	byLength []*Place // longest path first
}

// LoadPlacement reads the placement file of the graph's folder and checks it
// against the graph. It returns a nil Placement when the folder has no
// placement file. The problems are sorted by line and column; a line with an
// error is not part of the Placement.
func LoadPlacement(g *Graph) (*Placement, []intent.Problem, error) {
	file := filepath.Join(g.Dir, PlacementFile)
	src, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", file, err)
	}
	pl := &Placement{File: file}
	var problems []intent.Problem
	add := func(loc intent.Loc, sev intent.Severity, code, format string, args ...any) {
		problems = append(problems, intent.Problem{Loc: loc, Severity: sev, Code: code, Msg: fmt.Sprintf(format, args...)})
	}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		var perr *kdl.Error
		if !errors.As(err, &perr) {
			return nil, nil, fmt.Errorf("parse %s: %w", file, err)
		}
		add(intent.Loc{File: file, Line: perr.Pos.Line, Col: perr.Pos.Column}, intent.Error, "syntax",
			"%s (the graph is KDL version 2)", perr.Msg)
		return pl, problems, nil
	}
	placed := map[*Node]*Place{}
	byPath := map[string]*Place{}
	for _, kn := range kdl.Active(doc.Nodes) {
		loc := at(file, kn.Pos)
		if kn.Name != "place" {
			add(loc, intent.Error, "unknown-child", "%s holds only place lines, not %q", PlacementFile, kn.Name)
			continue
		}
		if p := pl.place(g, kn, file, placed, byPath, add); p != nil {
			pl.Places = append(pl.Places, p)
		}
	}
	pl.byLength = append(pl.byLength, pl.Places...)
	sort.SliceStable(pl.byLength, func(i, j int) bool { return len(pl.byLength[i].clean) > len(pl.byLength[j].clean) })

	for _, n := range g.Nodes {
		k, ok := kindOf(n.Kind)
		if !ok || k.Family != FamilyArchitecture || n.Kind == "system" || n.Kind == "outside" || placed[n] != nil {
			continue
		}
		if !hasPlaceLine(doc, g, n) {
			add(n.Loc, intent.Warning, "no-placement", "%q is placed in no line of %s", n.Path, PlacementFile)
		}
	}
	SortProblems(problems)
	return pl, problems, nil
}

// hasPlaceLine reports whether a place line names the node, even a line
// that has another error: that error is reported, and so need not be
// followed by a warning that the node is unplaced.
func hasPlaceLine(doc *kdl.Document, g *Graph, n *Node) bool {
	for _, kn := range kdl.Active(doc.Nodes) {
		if kn.Name != "place" {
			continue
		}
		if e := firstArgEntry(kn); e != nil && e.Value.Kind == kdl.String {
			if r, err := g.Resolve(e.Value.Str()); err == nil && r == n {
				return true
			}
		}
	}
	return false
}

// place checks one place line. It returns nil when the line has an error.
// A node and a path the line names are recorded in placed and byPath even
// when the line has another error, so that a later line naming either is
// reported as a duplicate.
func (pl *Placement) place(g *Graph, kn *kdl.Node, file string, placed map[*Node]*Place, byPath map[string]*Place,
	add func(intent.Loc, intent.Severity, string, string, ...any)) *Place {
	loc := at(file, kn.Pos)
	bad := false
	fail := func(l intent.Loc, code, format string, args ...any) {
		add(l, intent.Error, code, format, args...)
		bad = true
	}
	var args []*kdl.Entry
	var langEntry *kdl.Entry
	for _, e := range kn.Entries {
		if e.CommentedOut {
			continue
		}
		switch {
		case !e.IsProp:
			args = append(args, e)
			if e.Value.Kind != kdl.String {
				fail(at(file, e.Pos), "bad-value", "place takes strings")
			}
		case e.Key == "language":
			langEntry = e
		default:
			fail(at(file, e.Pos), "unknown-property", "place has no property %q", e.Key)
		}
	}
	if len(args) != 2 {
		fail(loc, "bad-value", "place takes a node and a path, not %d argument(s)", len(args))
		return nil
	}
	language := ""
	switch {
	case langEntry == nil:
		fail(loc, "bad-value", "place needs language=")
	case langEntry.Value.Kind != kdl.String:
		fail(at(file, langEntry.Pos), "bad-value", "language is a string")
	case !contains(Languages, langEntry.Value.Str()):
		fail(at(file, langEntry.Pos), "unknown-language", "%q is not a language (the languages are %s)",
			langEntry.Value.Str(), strings.Join(Languages, ", "))
	default:
		language = langEntry.Value.Str()
	}
	if args[0].Value.Kind != kdl.String || args[1].Value.Kind != kdl.String {
		return nil
	}

	node, err := g.Resolve(args[0].Value.Str())
	nodeOK := false
	switch {
	case err != nil:
		fail(at(file, args[0].Pos), "unknown-reference", "%v", err)
	case node.Kind == "outside":
		fail(at(file, args[0].Pos), "wrong-kind", "%q is an outside node: no code of the project is in it", node.Path)
	default:
		if k, ok := kindOf(node.Kind); ok && k.Family != FamilyArchitecture {
			fail(at(file, args[0].Pos), "wrong-kind", "place names an architecture node; %q is a %s", node.Path, node.Kind)
		} else if prev := placed[node]; prev != nil {
			fail(at(file, args[0].Pos), "duplicate-placement", "%q is already placed at %s", node.Path, prev.Loc)
		} else {
			nodeOK = true
		}
	}

	written := args[1].Value.Str()
	clean, folder, ok := cleanPlacePath(written)
	if !ok {
		fail(at(file, args[1].Pos), "bad-path", "%q is no path inside the project folder: write it relative to the folder that holds graph/", written)
	} else if language == "go" && !folder {
		fail(at(file, args[1].Pos), "bad-path", "%q is a file: a Go node is placed on a package folder (a path ending in /), because a Go import names a package", written)
		ok = false
	} else if prev := byPath[clean]; prev != nil {
		fail(at(file, args[1].Pos), "duplicate-path", "%q is already the path of another place line at %s", written, prev.Loc)
		ok = false
	}
	pp := &Place{Node: node, Path: written, Language: language, Loc: loc, clean: clean, folder: folder}
	if nodeOK {
		placed[node] = pp
	}
	if ok {
		byPath[clean] = pp
	}
	if bad {
		return nil
	}
	return pp
}

// cleanPlacePath normalizes a written path. A path ending in a slash, with
// no extension, or naming the project folder is a folder. ok is false for
// an empty path, an absolute one and one that leaves the project folder.
func cleanPlacePath(p string) (clean string, folder, ok bool) {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.IsAbs(p) {
		return "", false, false
	}
	p = filepath.ToSlash(p)
	slash := strings.HasSuffix(p, "/")
	c := path.Clean(p)
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", false, false
	}
	if c == "." {
		return "", true, true
	}
	return c, slash || path.Ext(c) == "", true
}

// Owner returns the node that holds a file or folder of the project, given
// relative to the folder the paths are written from, or nil when no node
// does. The node whose placed path is the longest prefix of it holds it. A
// folder, such as a Go package an import names, ends in a slash.
func (pl *Placement) Owner(p string) *Node {
	p = filepath.ToSlash(p)
	isDir := strings.HasSuffix(p, "/")
	c := path.Clean(p)
	if c == "." {
		c = ""
	}
	probe := c + "/"
	if c == "" {
		probe = ""
	}
	for _, pp := range pl.byLength {
		if pp.folder {
			prefix := pp.clean + "/"
			if pp.clean == "" {
				prefix = "" // the project folder holds everything
			}
			if strings.HasPrefix(probe, prefix) {
				return pp.Node
			}
		} else if !isDir && c == pp.clean {
			return pp.Node
		}
	}
	return nil
}

// Langs are the readers the placed languages need, without repeats.
func (pl *Placement) Langs() []code.Lang {
	var out []code.Lang
	seen := map[code.Lang]bool{}
	for _, p := range pl.Places {
		if l, ok := code.ForLanguage(p.Language); ok && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}
