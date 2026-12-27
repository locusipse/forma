package arch

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/diag"
)

const questionKind = "question"

// Why a question is not asked.
const (
	RefusedInput = "input" // the input is not a question
	RefusedAbout = "about" // what it is about is no node a question can be about
	RefusedName  = "name"  // the name cannot be its name
	RefusedGraph = "graph" // the graph takes no question as it is
)

// A Refusal is why the graph was given no question.
type Refusal struct{ Kind, Why string }

func (r *Refusal) Error() string { return r.Why }

func refuse(kind, format string, args ...any) error {
	return &Refusal{kind, fmt.Sprintf(format, args...)}
}

// A Question is an open question as it is asked. Name, Text and Recommend are
// "" when there is none. About holds a name or an ID ending of each node.
type Question struct {
	Name, Text      string
	About, Options  []string
	Recommend, Undo string
}

// ReadQuestion reads a question given as a JSON object with the keys name,
// text, about, options, recommend and undo, of which about, options and undo
// are needed. What it refuses is a *Refusal.
func ReadQuestion(raw []byte) (Question, error) {
	var q Question
	bad := func(format string, args ...any) (Question, error) {
		return Question{}, refuse(RefusedInput, format, args...)
	}
	if !utf8.Valid(raw) {
		return bad("the question is not UTF-8")
	}
	var value any
	if err := decodeJSON(raw, &value); err != nil {
		return bad("the question cannot be read as JSON: %v", err)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return bad("the question is not a JSON object")
	}
	keys := make([]string, 0, len(object))
	for k := range object {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	said := func(v any) (string, bool) {
		s, ok := v.(string)
		return s, ok && strings.TrimSpace(s) != ""
	}
	for _, key := range keys {
		var one *string
		var list *[]string
		switch key {
		case "name":
			one = &q.Name
		case "text":
			one = &q.Text
		case "recommend":
			one = &q.Recommend
		case "undo":
			one = &q.Undo
		case "about":
			list = &q.About
		case "options":
			list = &q.Options
		default:
			return bad("%q is no key of a question: they are name, text, about, options, recommend and undo", key)
		}
		if one != nil {
			s, ok := said(object[key])
			if !ok {
				return bad("%s is a string that is not empty", key)
			}
			*one = s
			continue
		}
		entries, ok := object[key].([]any)
		if !ok {
			return bad("%s is a list of strings", key)
		}
		for _, e := range entries {
			s, ok := said(e)
			if !ok {
				return bad("%s is a list of strings, none of them empty", key)
			}
			if key == "options" && slices.Contains(*list, s) {
				return bad("the option %q is there twice", s)
			}
			*list = append(*list, s)
		}
	}
	switch {
	case len(q.About) == 0:
		return bad("about names no node: give at least one")
	case len(q.Options) == 0:
		return bad("options is empty: give at least one")
	case !slices.Contains(Undos, q.Undo):
		return bad("undo is one of %s, not %q", strings.Join(Undos, ", "), q.Undo)
	}
	return q, nil
}

type questionManifest struct {
	Forma     string         `json:"forma"`
	Version   int            `json:"version"`
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Name      string         `json:"name"`
	Parent    string         `json:"parent"`
	Status    string         `json:"status"`
	About     []string       `json:"about"`
	Options   []string       `json:"options"`
	Recommend string         `json:"recommend,omitempty"`
	Undo      string         `json:"undo"`
	Files     []ManifestFile `json:"files"`
}

// An Asked is the question that stands in the graph for one that was asked.
type Asked struct {
	ID, Name, Status string
	Existed          bool // it was there, and nothing was written
}

// Ask writes an open question under the product. A question that is there with
// the same content, open or answered, is returned instead, so that a caller can
// ask again; with no name, one of any name is. It changes no other node, and
// writes nothing to a graph that has lint errors or would have them. The folder
// appears whole or not at all. What it refuses is a *Refusal.
func (g *Graph) Ask(q Question, problems []diag.Problem) (Asked, error) {
	if why := g.errorsIn(problems); why != "" {
		return Asked{}, refuse(RefusedGraph, "the graph has errors, so nothing is written:\n%s", why)
	}
	product := g.root()
	if product == nil {
		return Asked{}, refuse(RefusedGraph, "the graph has no readable product node for a question to be under")
	}
	var about []string
	for _, ref := range q.About {
		n, err := g.Resolve(ref)
		switch {
		case err != nil:
			return Asked{}, refuse(RefusedAbout, "about: %v", err)
		case n.IsRecord():
			return Asked{}, refuse(RefusedAbout, "about: %s is a %s, and a question is about a node that is no record", n.Path, n.Kind)
		case !slices.Contains(about, n.ID):
			about = append(about, n.ID)
		}
	}
	there := g.Nodes
	if q.Name != "" {
		if !nodeName.MatchString(q.Name) {
			return Asked{}, refuse(RefusedName, "%q cannot be a name, which has no dot, no control character and no space at either end", q.Name)
		}
		there = nil
		if other := g.byPath[q.Name]; other != nil {
			there = []*Node{other}
		}
	}
	for _, n := range there {
		same, err := n.asks(q, about)
		if err != nil {
			return Asked{}, err
		}
		if same {
			return Asked{ID: n.ID, Name: n.Name, Status: n.Manifest.Status, Existed: true}, nil
		}
	}
	if q.Name != "" && len(there) > 0 {
		return Asked{}, refuse(RefusedName, "the name %q is already used by %s", q.Name, there[0].ID)
	}
	id, _ := Mint(questionKind)
	name := q.Name
	if name == "" {
		name = questionKind + "-" + strings.ToLower(strings.TrimPrefix(Short(id), "Q-"))
		if other := g.byPath[name]; other != nil {
			return Asked{}, refuse(RefusedName, "the name %q is already used by %s", name, other.ID)
		}
	}
	m := questionManifest{
		Forma: "node", Version: 1, ID: id, Kind: questionKind, Name: name, Parent: product.ID, Status: StatusOpen,
		About: about, Options: q.Options, Recommend: q.Recommend, Undo: q.Undo, Files: []ManifestFile{},
	}
	var files []folderFile
	if q.Text != "" {
		m.Files = append(m.Files, ManifestFile{Path: textFile, Type: "prose"})
		files = append(files, folderFile{textFile, []byte(q.Text)})
	}
	if err := g.tryFolder(id, m, files); err != nil {
		return Asked{}, err
	}
	if err := g.addFolder(id, m, files); err != nil {
		return Asked{}, fmt.Errorf("write the question: %w", err)
	}
	return Asked{ID: id, Name: name, Status: StatusOpen}, nil
}

// asks reports whether the node is a question with the content of q, which is
// about the nodes with the IDs in about.
func (n *Node) asks(q Question, about []string) (bool, error) {
	m := n.Manifest
	if n.Kind != questionKind || m.Recommend != q.Recommend || m.Undo != q.Undo || !slices.Equal(m.Options, q.Options) {
		return false, nil
	}
	had, want := slices.Clone(m.About), slices.Clone(about)
	slices.Sort(had)
	slices.Sort(want)
	if !slices.Equal(slices.Compact(had), want) {
		return false, nil
	}
	text, err := n.Prose()
	return text == q.Text, err
}

// tryFolder adds the folder to a copy of the graph and lints that, so that a
// folder that would leave errors is never written to the graph.
func (g *Graph) tryFolder(id string, manifest any, files []folderFile) error {
	folder, err := os.MkdirTemp("", "forma-ask-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	dir := filepath.Join(folder, "graph")
	if err := CopyGraph(g.Dir, dir, atomicfile.Write); err != nil {
		return err
	}
	draft := &Graph{Dir: dir}
	if err := draft.addFolder(id, manifest, files); err != nil {
		return err
	}
	after, problems, err := Load(dir)
	if err != nil {
		return err
	}
	if why := after.errorsIn(problems); why != "" {
		return refuse(RefusedGraph, "the graph would have errors, so nothing is written:\n%s", why)
	}
	return nil
}

// errorsIn lists the errors among problems, a line each with its place in the
// graph.
func (g *Graph) errorsIn(problems []diag.Problem) string {
	var lines bytes.Buffer
	for _, p := range problems {
		if p.Severity != diag.Error {
			continue
		}
		if rel, err := filepath.Rel(g.Dir, p.Loc.File); err == nil {
			p.Loc.File = filepath.ToSlash(rel)
		}
		fmt.Fprintln(&lines, p)
	}
	return strings.TrimSuffix(lines.String(), "\n")
}
