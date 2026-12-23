package arch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/patch"
)

// A change set is a proposal that holds the change it proposes: the difference
// between two graph folders, and a report of what it touches. Accepting the
// proposal applies the whole difference.

const (
	proposalPrefix = "PROP"
	changeFile     = "change.diff"
	reportFile     = "report.json"

	// The types of the two files, which only a proposal holds.
	changeType = "change"
	reportType = "report"
)

// ErrChange is why a difference cannot be a change set.
var ErrChange = errors.New("it is not proposed")

// Undos are the costs to undo that a record may state.
var Undos = []string{"cheap", "costly", "one-way"}

// graphFiles reads every file of a graph folder but those with a name that
// starts with a dot, by path. It follows no symbolic link.
func graphFiles(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		if isHidden(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a plain file", rel)
		}
		out[filepath.ToSlash(rel)], err = os.ReadFile(p)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	return out, nil
}

// notChanged says why a change set may not touch a file of the graph, or "".
func notChanged(file string) string {
	for _, part := range strings.Split(file, "/") {
		if isHidden(part) {
			return "a name that starts with a dot is not part of the graph"
		}
	}
	switch prefix, _, _ := ParseID(strings.Split(file, "/")[0]); prefix {
	case dropPrefix:
		return "a drop is never edited"
	case proposalPrefix:
		return "a change set holds no other proposal"
	}
	return ""
}

// Difference is what turns the graph base into the graph settled, as a change
// set holds it. Settled is changed with the records moved that its new decisions
// settle, or changed itself. It refuses a change that is empty, that touches a
// drop or a proposal, or in which changed moves a status, which only the program
// and the author do.
func Difference(base, changed, settled *Graph) ([]byte, error) {
	for _, n := range changed.Nodes {
		if was := base.byID[n.ID]; was != nil && was.Manifest.Status != n.Manifest.Status {
			return nil, fmt.Errorf("the status of %s went from %q to %q, and a change set moves no status: %w", n.Path, was.Manifest.Status, n.Manifest.Status, ErrChange)
		}
	}
	before, err := graphFiles(base.Dir)
	if err != nil {
		return nil, err
	}
	after, err := graphFiles(settled.Dir)
	if err != nil {
		return nil, err
	}
	diff, err := patch.Diff(before, after)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", err, ErrChange)
	}
	if len(diff) == 0 {
		return nil, fmt.Errorf("the two graphs are the same: %w", ErrChange)
	}
	if _, err := readChange(diff); err != nil {
		return nil, fmt.Errorf("%v: %w", err, ErrChange)
	}
	return diff, nil
}

func readChange(diff []byte) ([]patch.File, error) {
	files, err := patch.Parse(diff)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errors.New("it changes nothing")
	}
	for _, f := range files {
		if why := notChanged(f.Path); why != "" {
			return nil, fmt.Errorf("it touches %s: %s", f.Path, why)
		}
	}
	return files, nil
}

// fileOf gives the path of the node's one file of a type, or "".
func (n *Node) fileOf(kind string) string {
	for _, f := range n.Manifest.Files {
		if f.Type == kind {
			return filepath.Join(n.Manifest.Dir, filepath.FromSlash(path.Clean(f.Path)))
		}
	}
	return ""
}

// HasChange reports whether the node is a proposal that holds a change set.
func (n *Node) HasChange() bool { return n.fileOf(changeType) != "" }

// Change reads the change a proposal holds. It is empty for one that holds none.
func (n *Node) Change() ([]patch.File, error) {
	diff, err := n.ChangeBytes()
	if diff == nil || err != nil {
		return nil, err
	}
	return readChange(diff)
}

// ChangeBytes reads the change a proposal holds as it is written, or nil.
func (n *Node) ChangeBytes() ([]byte, error) {
	file := n.fileOf(changeType)
	if file == "" {
		return nil, nil
	}
	diff, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read the change of %s: %w", n.ID, err)
	}
	return diff, nil
}

// ChangeReport reads the report a proposal holds beside its change, or nil.
func (n *Node) ChangeReport() (json.RawMessage, error) {
	file := n.fileOf(reportType)
	if file == "" {
		return nil, nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read the report of %s: %w", n.ID, err)
	}
	if !json.Valid(b) {
		return nil, fmt.Errorf("the report of %s is not JSON", n.ID)
	}
	return b, nil
}

// changeProblems checks the files only a proposal holds: one change that can be
// read, with one report that is JSON.
func changeProblems(n *Node) []diag.Problem {
	count := map[string]int{}
	var problems []diag.Problem
	for i, f := range n.Manifest.Files {
		if f.Type != changeType && f.Type != reportType {
			continue
		}
		field := fmt.Sprintf("files[%d]", i)
		if count[f.Type]++; n.Kind != "proposal" {
			problems = append(problems, fileErr(n.File(), field, "record-template", "only a proposal holds a file of type %s", f.Type))
		} else if count[f.Type] > 1 {
			problems = append(problems, fileErr(n.File(), field, "record-template", "a proposal has one file of type %s, and %q is a second", f.Type, f.Path))
		}
	}
	if len(problems) > 0 {
		return problems
	}
	if count[changeType] != count[reportType] {
		return []diag.Problem{fileErr(n.File(), "files", "record-template", "a proposal has a file of type %s and one of type %s, or neither", changeType, reportType)}
	}
	if count[changeType] == 0 {
		return nil
	}
	if _, err := n.Change(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		problems = append(problems, fileErr(n.fileOf(changeType), "", "bad-change", "the change cannot be read: %v", err))
	}
	if _, err := n.ChangeReport(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		problems = append(problems, fileErr(n.fileOf(reportType), "", "bad-change", "%v", err))
	}
	return problems
}

// A step is one file of a graph as it is and as a change leaves it.
type step struct {
	file        string
	now, after  []byte
	has, remain bool
}

// stepsOf works out what a change does to the files of a graph folder, and
// fails when it cannot be applied to all of them. A file that is already as the
// change leaves it needs no step.
func stepsOf(graphDir string, files []patch.File) ([]step, error) {
	var steps []step
	for _, f := range files {
		if why := notChanged(f.Path); why != "" {
			return nil, fmt.Errorf("the change touches %s: %s", f.Path, why)
		}
		info, link, err := statInside(graphDir, f.Path)
		switch {
		case link:
			return nil, fmt.Errorf("%s goes through a symbolic link", f.Path)
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return nil, err
		case err == nil && !info.Mode().IsRegular():
			return nil, fmt.Errorf("%s is not a plain file", f.Path)
		}
		s := step{file: filepath.Join(graphDir, filepath.FromSlash(f.Path)), has: err == nil}
		if s.has {
			if s.now, err = os.ReadFile(s.file); err != nil {
				return nil, err
			}
		}
		if s.after, s.remain, err = f.Apply(s.now, s.has); err != nil {
			return nil, err
		}
		if s.has != s.remain || string(s.now) != string(s.after) {
			steps = append(steps, s)
		}
	}
	return steps, nil
}

// CanApply says why a change cannot be applied to a graph folder, or nil.
func CanApply(graphDir string, files []patch.File) error {
	_, err := stepsOf(graphDir, files)
	return err
}

// ApplyChange applies a change to a graph folder, all of it or none: every file
// is worked out before the first is written, and when one cannot be written
// those before it are put back. A change that was cut off can be applied again.
func ApplyChange(graphDir string, files []patch.File, write func(file string, data []byte) error) error {
	steps, err := stepsOf(graphDir, files)
	if err != nil {
		return err
	}
	set := func(file string, data []byte, there bool) error {
		if there {
			return write(file, data)
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		// a folder that is now empty goes too, up to the graph's own
		for dir := filepath.Dir(file); dir != filepath.Clean(graphDir) && os.Remove(dir) == nil; {
			dir = filepath.Dir(dir)
		}
		return nil
	}
	for i, s := range steps {
		if err := set(s.file, s.after, s.remain); err != nil {
			for j := i; j >= 0; j-- {
				if back := set(steps[j].file, steps[j].now, steps[j].has); back != nil {
					err = fmt.Errorf("%w; %s could not be put back: %v", err, steps[j].file, back)
				}
			}
			return fmt.Errorf("apply the change: %w", err)
		}
	}
	return nil
}

// CopyGraph copies the files of a graph folder into a new folder.
func CopyGraph(graphDir, to string, write func(file string, data []byte) error) error {
	files, err := graphFiles(graphDir)
	if err != nil {
		return err
	}
	for p, b := range files {
		if err := write(filepath.Join(to, filepath.FromSlash(p)), b); err != nil {
			return err
		}
	}
	return nil
}

// aboutChange lists the nodes of g that a proposal is about: each node the
// change touches, or for a record the nodes it is about. A node that is not in
// g yet, or that the change removes, gives way to the nearest one above it that
// is in both.
func (g *Graph) aboutChange(base, changed *Graph, files []patch.File) []string {
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		for hops := 0; id != "" && hops <= len(base.Nodes)+len(changed.Nodes); hops++ {
			n := changed.byID[id]
			if t := g.byID[id]; n != nil && t != nil && !t.IsRecord() {
				if !seen[id] {
					seen[id] = true
					out = append(out, id)
				}
				return
			}
			if n == nil {
				n = base.byID[id]
			}
			if n == nil || n.Parent == nil {
				return
			}
			id = n.Parent.ID
		}
	}
	for _, f := range files {
		id := strings.Split(f.Path, "/")[0]
		n := changed.byID[id]
		if n == nil {
			n = base.byID[id]
		}
		if n != nil && n.IsRecord() {
			for _, about := range n.Manifest.About {
				add(about)
			}
			continue
		}
		add(id)
	}
	if len(out) == 0 {
		if p := g.root(); p != nil {
			out = append(out, p.ID)
		}
	}
	return out
}

// root is the product node, or nil in a graph that has none that can be read.
func (g *Graph) root() *Node {
	for _, n := range g.Nodes {
		if n.Kind == ProductKind {
			return n
		}
	}
	return nil
}

// A ChangeSet is what a new proposal is made of.
type ChangeSet struct {
	Name          string // "" for one made from the ID
	Text          string // why, in Markdown; "" for none
	From          string // the ID of the drop it was made from, or ""
	Undo          string // one of Undos, or ""
	Base, Changed *Graph
	Diff          []byte // from Difference
	Report        []byte // JSON
}

type proposalManifest struct {
	Forma   string         `json:"forma"`
	Version int            `json:"version"`
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Name    string         `json:"name"`
	Parent  string         `json:"parent"`
	Status  string         `json:"status"`
	From    string         `json:"from,omitempty"`
	About   []string       `json:"about"`
	Undo    string         `json:"undo,omitempty"`
	Files   []ManifestFile `json:"files"`
}

// AddProposal writes a change set as an open proposal under the product and
// returns its ID and its name. An open proposal that holds the same change is
// returned as it is, so a caller that was cut off can ask again. It changes no
// other node. The graph may have problems elsewhere. The folder appears whole or
// not at all.
func (g *Graph) AddProposal(c ChangeSet) (id, named string, err error) {
	product := g.root()
	switch {
	case product == nil:
		return "", "", fmt.Errorf("the graph has no readable product node for a proposal to be under: %w", ErrChange)
	case !utf8.ValidString(c.Text):
		return "", "", fmt.Errorf("the text is not UTF-8: %w", ErrChange)
	}
	files, err := readChange(c.Diff)
	if err != nil {
		return "", "", fmt.Errorf("%v: %w", err, ErrChange)
	}
	if n, err := g.sameProposal(c); n != nil || err != nil {
		if err != nil {
			return "", "", err
		}
		return n.ID, n.Name, nil
	}
	if d := g.byID[c.From]; d != nil && d.Manifest.Status != StatusNew {
		return "", "", fmt.Errorf("the drop %s is %s, and a change set is made from a new one: %w", d.Path, d.Manifest.Status, ErrChange)
	}
	id, _ = Mint("proposal")
	name := c.Name
	if name == "" {
		name = "change-" + strings.ToLower(strings.TrimPrefix(Short(id), proposalPrefix+"-"))
	}
	if !nodeName.MatchString(name) {
		return "", "", fmt.Errorf("%q cannot be a name, which has no dot, no control character and no space at either end: %w", name, ErrChange)
	}
	if other := g.byPath[name]; other != nil {
		return "", "", fmt.Errorf("the name %q is already used by %s: %w", name, other.ID, ErrChange)
	}
	m := proposalManifest{
		Forma: "node", Version: 1, ID: id, Kind: "proposal", Name: name, Parent: product.ID, Status: StatusOpen,
		From: c.From, About: g.aboutChange(c.Base, c.Changed, files), Undo: c.Undo,
	}
	hold := []folderFile{{changeFile, c.Diff}, {reportFile, c.Report}}
	if strings.TrimSpace(c.Text) != "" {
		m.Files = append(m.Files, ManifestFile{Path: textFile, Type: "prose"})
		hold = append(hold, folderFile{textFile, []byte(c.Text)})
	}
	m.Files = append(m.Files, ManifestFile{Path: changeFile, Type: changeType}, ManifestFile{Path: reportFile, Type: reportType})
	if err := g.addFolder(id, m, hold); err != nil {
		return "", "", fmt.Errorf("write the proposal: %w", err)
	}
	return id, name, nil
}

// sameProposal finds an open proposal made from the same drop that holds the
// same change.
func (g *Graph) sameProposal(c ChangeSet) (*Node, error) {
	for _, n := range g.Nodes {
		if n.Kind != "proposal" || n.Manifest.Status != StatusOpen || n.Manifest.From != c.From || !n.HasChange() {
			continue
		}
		diff, err := os.ReadFile(n.fileOf(changeType))
		if err != nil {
			return nil, err
		}
		if string(diff) == string(c.Diff) {
			return n, nil
		}
	}
	return nil, nil
}
