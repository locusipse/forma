package arch

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/diag"
)

// PlacementFile is the file that says which files of the project belong to
// which node. It sits in the graph folder, apart from the node folders, and
// holds no nodes: LoadPlacement reads it.
//
//	{"forma": "placement", "version": 1, "places": [
//	  {"node": "LIB-...", "path": "src/search/", "language": "go"}
//	]}
//
// A place names a node by its ID. In a project folder, where the code is
// elsewhere, a place also names one of the project's repositories and its path
// is relative to that repository.
const PlacementFile = "placement.json"

// Languages are the values of the language key of a place.
var Languages = []string{"go", "c", "cpp", "ts", "js"}

// Repositories are those of the project whose folder holds the graph.
type Repositories struct{ Names []string }

// A Place is one valid entry of the placement file: a node and the files it
// holds.
type Place struct {
	Node       *Node
	Repository string // "" for a graph beside its code
	Path       string // as written
	Language   string
	Loc        diag.Loc

	clean  string // slash-separated, no trailing slash; "" for the project folder
	folder bool
}

// Dir is the path in its shortest form, without a trailing slash, or "" for the
// whole folder. Code that compares paths uses it, not Path.
func (p *Place) Dir() string { return p.clean }

// A Placement is the valid places of graph/placement.json.
type Placement struct {
	File   string
	Places []*Place

	byLength []*Place // longest path first
}

// LoadPlacement reads the placement file of the graph's folder and checks it
// against the graph. It returns a nil Placement when the folder has no
// placement file. The problems are sorted by file, line and column; an entry
// with an error is not part of the Placement. repos is nil for a graph beside
// its code, where a place may name no repository; in a project folder it holds
// the names a place may give, and every place gives one.
func LoadPlacement(g *Graph, repos *Repositories) (*Placement, []diag.Problem, error) {
	file := filepath.Join(g.Dir, PlacementFile)
	src, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", file, err)
	}
	pl := &Placement{File: file}
	var problems []diag.Problem
	loc := diag.Loc{File: file, Line: 1, Col: 1}
	add := func(code, field, format string, args ...any) {
		problems = append(problems, diag.Problem{Loc: loc, Severity: diag.Error, Code: code, Msg: fieldMsg(field, fmt.Sprintf(format, args...))})
	}
	var doc any
	if err := decodeJSON(src, &doc); err != nil {
		return pl, []diag.Problem{syntaxProblem(file, src, err)}, nil
	}
	top, ok := doc.(map[string]any)
	if !ok {
		add("bad-value", "", "the placement file is one JSON object")
		return pl, problems, nil
	}
	for key := range top {
		if key != "forma" && key != "version" && key != "places" {
			add("unknown-property", key, "is not a key of the placement file")
		}
	}
	if top["forma"] != "placement" {
		add("bad-value", "forma", `must be "placement"`)
	}
	if v, ok := top["version"].(interface{ String() string }); !ok || v.String() != "1" {
		add("bad-value", "version", "must be 1")
	}
	list, ok := top["places"].([]any)
	if !ok {
		add("bad-value", "places", "must be an array of places")
		return pl, problems, nil
	}
	placed := map[*Node]*Place{}
	named := map[string]bool{} // IDs that a place names, even one with another error
	byPath := map[string]*Place{}
	for i, item := range list {
		if p := pl.place(g, repos, i, item, loc, placed, byPath, named, add); p != nil {
			pl.Places = append(pl.Places, p)
		}
	}
	pl.byLength = append(pl.byLength, pl.Places...)
	sort.SliceStable(pl.byLength, func(i, j int) bool { return len(pl.byLength[i].clean) > len(pl.byLength[j].clean) })

	for _, n := range g.Nodes {
		k, ok := kindOf(n.Kind)
		if !ok || k.Family != FamilyArchitecture || n.Kind == "system" || n.Kind == "outside" || n.Parked() || placed[n] != nil || named[n.ID] {
			continue
		}
		problems = append(problems, diag.Problem{Loc: loc, Severity: diag.Warning, Code: "no-placement",
			Msg: fmt.Sprintf("%q is placed in no entry of %s", n.Path, PlacementFile)})
	}
	SortProblems(problems)
	return pl, problems, nil
}

// place checks one entry of the placement file. It returns nil when the entry
// has an error. A node and a path the entry names are recorded even when the
// entry has another error, so that a later entry naming either is reported
// as a duplicate.
func (pl *Placement) place(g *Graph, repos *Repositories, i int, item any, loc diag.Loc, placed map[*Node]*Place, byPath map[string]*Place, named map[string]bool,
	add func(code, field, format string, args ...any)) *Place {
	at := fmt.Sprintf("places[%d]", i)
	bad := false
	fail := func(code, key, format string, args ...any) {
		field := at
		if key != "" {
			field += "." + key
		}
		add(code, field, format, args...)
		bad = true
	}
	m, ok := item.(map[string]any)
	if !ok {
		fail("bad-value", "", "a place is an object with a node, a path and a language")
		return nil
	}
	for key := range m {
		if key != "node" && key != "path" && key != "language" && (key != "repository" || repos == nil) {
			fail("unknown-property", key, "is not a key of a place")
		}
	}
	str := func(key string) (string, bool) {
		v, present := m[key]
		if !present {
			fail("bad-value", key, "a place needs %s", key)
			return "", false
		}
		s, ok := v.(string)
		if !ok {
			fail("bad-value", key, "must be a string")
			return "", false
		}
		return s, true
	}
	id, idOK := str("node")
	written, pathOK := str("path")
	lang, langOK := str("language")
	if langOK && !contains(Languages, lang) {
		fail("unknown-language", "language", "%q is not a language (the languages are %s)", lang, strings.Join(Languages, ", "))
		langOK = false
	}
	repo, repoOK := "", true
	if repos != nil {
		if repo, repoOK = str("repository"); repoOK && !contains(repos.Names, repo) {
			has := "it has " + strings.Join(repos.Names, ", ")
			if len(repos.Names) == 0 {
				has = "it has none"
			}
			fail("unknown-repository", "repository", "%q is no repository of the project (%s)", repo, has)
			repoOK = false
		}
	}
	if !idOK || !pathOK {
		return nil
	}

	nodeOK := false
	node := g.ByID(id)
	switch {
	case node == nil:
		fail("unknown-reference", "node", "%q is the ID of no node of the graph", id)
	case node.Kind == "outside":
		fail("wrong-kind", "node", "%q is an outside node: no code of the project is in it", node.Path)
	default:
		named[id] = true
		if k, ok := kindOf(node.Kind); ok && k.Family != FamilyArchitecture {
			fail("wrong-kind", "node", "place names an architecture node; %q is a %s", node.Path, node.Kind)
		} else if prev := placed[node]; prev != nil {
			fail("duplicate-placement", "node", "%q is already placed at %s", node.Path, prev.Loc)
		} else {
			nodeOK = true
		}
	}

	clean, folder, ok := cleanPlacePath(written)
	if !ok {
		if repos != nil {
			fail("bad-path", "path", "%q is no path inside a repository: write it relative to the repository's folder", written)
		} else {
			fail("bad-path", "path", "%q is no path inside the project folder: write it relative to the folder that holds graph/", written)
		}
	} else if langOK && lang == "go" && !folder {
		fail("bad-path", "path", "%q is a file: a Go node is placed on a package folder (a path ending in /), because a Go import names a package", written)
		ok = false
	} else if prev := byPath[repo+"\x00"+clean]; repoOK && prev != nil {
		fail("duplicate-path", "path", "%q is already the path of another place at %s", written, prev.Loc)
		ok = false
	}
	pp := &Place{Node: node, Repository: repo, Path: written, Language: lang, Loc: diag.Loc{File: loc.File, Line: 1, Col: 1}, clean: clean, folder: folder}
	if nodeOK {
		placed[node] = pp
	}
	if ok && repoOK {
		byPath[repo+"\x00"+clean] = pp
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

// In is the places of one repository of a project: Owner and Langs of the
// result answer for paths relative to that repository.
func (pl *Placement) In(repository string) *Placement {
	out := &Placement{File: pl.File}
	for _, p := range pl.Places {
		if p.Repository == repository {
			out.Places = append(out.Places, p)
		}
	}
	for _, p := range pl.byLength {
		if p.Repository == repository {
			out.byLength = append(out.byLength, p)
		}
	}
	return out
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
