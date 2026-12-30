package cli

// forma change: a change of a project's design that any caller can use, made
// whole or not at all. The result is built in a copy of the graph, and only the
// files that differ are written, in one commit (project.Install).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/impact"
	"github.com/locusipse/forma/internal/patch"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/units"
)

// A changeRequest is what forma change try, apply and propose read.
type changeRequest struct {
	Graph string      `json:"graph,omitempty"` // the hash the caller read
	Name  string      `json:"name,omitempty"`
	Text  string      `json:"text,omitempty"` // why
	Undo  string      `json:"undo,omitempty"`
	Edits []arch.Edit `json:"edits,omitempty"`
	// From is a text to keep as a drop, which states what the edits add.
	From  *changeDrop      `json:"from,omitempty"`
	Links []project.LinkOp `json:"links,omitempty"`
	Specs bool             `json:"specs,omitempty"` // write the specs in the same commit
	// Green asks whether this node, "" for the whole graph, would be green.
	Green   *string `json:"green,omitempty"`
	Message string  `json:"message,omitempty"` // of the commit
	// key names the request in its commit where the request is drawn up from
	// what it changes, as that of link replace is.
	key string
}

type changeDrop struct {
	Name       string           `json:"name,omitempty"`
	Text       string           `json:"text"`
	Statements []arch.Statement `json:"statements,omitempty"`
}

// A changeAnswer is what they answer. Another program reads it.
type changeAnswer struct {
	Forma   string `json:"forma"` // "change"
	Version int    `json:"version"`
	Project string `json:"project"`
	Folder  string `json:"folder"`
	Applied bool   `json:"applied"`
	// Before says that the same request was applied earlier and still stands.
	Before bool `json:"before,omitempty"`
	// ChangedSince says, with Before, that a file it wrote has changed since.
	ChangedSince bool               `json:"changed_since,omitempty"`
	Commit       string             `json:"commit,omitempty"`
	Graph        string             `json:"graph"`
	Proposal     string             `json:"proposal,omitempty"`
	Name         string             `json:"name,omitempty"`
	Existed      bool               `json:"existed,omitempty"`
	Files        []string           `json:"files"`
	Links        []project.LinkDone `json:"links"`
	Specs        []string           `json:"specs"` // the spec files written
	Impact       *impact.Report     `json:"impact,omitempty"`
	Warnings     []string           `json:"warnings"`
	Green        json.RawMessage    `json:"green,omitempty"`
}

// A changeRefused is the answer when nothing is written.
type changeRefused struct {
	Forma   string `json:"forma"`
	Version int    `json:"version"`
	Refused string `json:"refused"`
	Why     string `json:"why"`
}

// The kinds of refusal.
const (
	refusedGraph       = "graph-changed"
	refusedUncommitted = "uncommitted"
	refusedEdits       = "edits"
	refusedLinks       = "links"
	refusedOther       = "other-changed"
	refusedFiles       = "files-changed"
	refusedCutShort    = "cut-short"
)

// A changeError is a refusal on its way out.
type changeError struct{ kind, why string }

func (e *changeError) Error() string { return e.why }

func refused(kind, format string, a ...any) error {
	return &changeError{kind, fmt.Sprintf(format, a...)}
}

// answerChange writes an answer, or the refusal that err is.
func answerChange(a *changeAnswer, err error, out, errw io.Writer) int {
	var no *changeError
	switch {
	case errors.As(err, &no):
	case errors.Is(err, project.ErrFilesChanged):
		no = &changeError{refusedFiles, err.Error()}
	case errors.Is(err, project.ErrCutShort):
		no = &changeError{refusedCutShort, err.Error()}
	case errors.Is(err, project.ErrOtherMoved):
		no = &changeError{refusedOther, err.Error()}
	case errors.Is(err, project.ErrLink):
		no = &changeError{refusedLinks, err.Error()}
	case errors.Is(err, arch.ErrChange) || errors.Is(err, arch.ErrDrop):
		no = &changeError{refusedEdits, err.Error()}
	case err != nil:
		return fail(errw, err)
	default:
		return writeAnswer(a, out, errw)
	}
	if code := writeAnswer(changeRefused{"change", 1, no.kind, no.why}, out, errw); code != ExitOK {
		return code
	}
	fmt.Fprintln(errw, "forma:", no.why)
	return ExitProblems
}

func changeUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: forma change read [--project P] [--node <node>]...")
	fmt.Fprintln(w, "       forma change try [--project P] <file | ->")
	fmt.Fprintln(w, "       forma change apply [--project P] <file | ->")
	fmt.Fprintln(w, "       forma change propose [--project P] <file | ->")
	fmt.Fprintln(w, "Each answers JSON. Exit codes: 0 done, 1 refused and nothing written, 2 usage or I/O error.")
}

func runChange(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		changeUsage(errw)
		return ExitUsage
	}
	switch args[0] {
	case "read":
		return runChangeRead(args[1:], out, errw)
	case "try", "apply", "propose":
	case "-h", "--help", "help":
		changeUsage(out)
		return ExitOK
	default:
		fmt.Fprintf(errw, "forma: unknown change command %q\n\n", args[0])
		changeUsage(errw)
		return ExitUsage
	}
	set := newFlags("change "+args[0], "<file | ->", errw)
	named := projectFlag(set)
	pos, code, ok := parse(set, args[1:])
	if !ok {
		return code
	}
	if len(pos) != 1 {
		set.Usage()
		return ExitUsage
	}
	var raw []byte
	var err error
	if pos[0] == "-" {
		raw, err = io.ReadAll(stdin)
	} else {
		raw, err = os.ReadFile(pos[0])
	}
	if err != nil {
		return fail(errw, fmt.Errorf("read the change: %w", err))
	}
	req, err := readChangeRequest(raw)
	if err != nil {
		return answerChange(nil, refused(refusedEdits, "the change cannot be read: %v", err), out, errw)
	}
	h, p, code := changeProject(*named, errw)
	if code != ExitOK {
		return code
	}
	do := map[string]func(project.Home, project.Project, changeRequest) (*changeAnswer, error){
		"try": tryDesign, "apply": applyDesign, "propose": proposeDesign,
	}[args[0]]
	a, err := do(h, p, req)
	return answerChange(a, err, out, errw)
}

func changeProject(named string, errw io.Writer) (project.Home, project.Project, int) {
	h, ref, code := linkProject(named, errw)
	if code != ExitOK {
		return h, project.Project{}, code
	}
	p, err := h.Get(ref)
	if err != nil {
		return h, p, fail(errw, err)
	}
	// One that was cut short from another home is noted there and not here.
	note, err := h.RecoverDir(p.Dir)
	if note != "" {
		fmt.Fprintln(errw, "forma:", note)
	}
	if err != nil {
		fmt.Fprintln(errw, "forma:", err) // the command refuses where it matters
	}
	return h, p, ExitOK
}

func readChangeRequest(raw []byte) (changeRequest, error) {
	var r changeRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return r, errors.New("there is more than one value")
	}
	tidyEdits(r.Edits)
	return r, nil
}

// trailer names a request in the message of the commit that made it.
func (r changeRequest) trailer() (string, error) {
	r.Green = nil // it asks something and changes nothing
	var asked any = r
	if r.key != "" {
		asked = r.key
	}
	data, err := json.Marshal(asked)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "Forma-Change: " + hex.EncodeToString(sum[:]), nil
}

func newAnswer(p project.Project) *changeAnswer {
	return &changeAnswer{Forma: "change", Version: 1, Project: p.ID, Folder: p.Dir,
		Files: []string{}, Links: []project.LinkDone{}, Specs: []string{}, Warnings: []string{}}
}

// committedGraph fails unless the graph of the folder can be changed: no
// change of it is half made and, with all, a commit holds every file of it.
func committedGraph(dir string, all bool) error {
	if project.CutShort(dir) {
		return project.CutShortError(dir)
	}
	dirty, err := project.Uncommitted(dir, project.GraphDir)
	if err == nil && dirty && all {
		err = refused(refusedUncommitted, "the graph in %s has changes that are not committed: commit or restore them, then run the command again", dir)
	}
	return err
}

func graphHash(folder string) (string, error) {
	return arch.ReadHash(filepath.Join(folder, project.GraphDir))
}

func (a *changeAnswer) sameGraph(folder, wanted string) error {
	now, err := graphHash(folder)
	if err != nil {
		return err
	}
	a.Graph = now
	if wanted != "" && wanted != now {
		return refused(refusedGraph, "the graph is not the one the change was made for: its hash is %s, not %s", now, wanted)
	}
	return nil
}

// doneBefore answers a request that commit made earlier.
func (a *changeAnswer) doneBefore(folder, commit string, stands bool) (*changeAnswer, error) {
	a.Applied, a.Before, a.ChangedSince, a.Commit = true, true, !stands, commit
	return a, a.sameGraph(folder, "")
}

func tryDesign(h project.Home, p project.Project, req changeRequest) (*changeAnswer, error) {
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	a := newAnswer(p)
	if err := committedGraph(p.Dir, true); err != nil {
		return nil, err
	}
	if err := a.sameGraph(p.Dir, req.Graph); err != nil {
		return nil, err
	}
	d, err := draw(h, p, req, a)
	defer d.remove()
	return a, err
}

func applyDesign(h project.Home, p project.Project, req changeRequest) (*changeAnswer, error) {
	trailer, err := req.trailer()
	if err != nil {
		return nil, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	a := newAnswer(p)
	if project.CutShort(p.Dir) {
		return nil, project.CutShortError(p.Dir)
	}
	// Asked again, as after a caller that was stopped before it had the answer.
	made, stands, err := project.MadeBefore(p.Dir, trailer)
	if err != nil {
		return nil, err
	}
	if made != "" {
		now, err := graphHash(p.Dir)
		if err != nil {
			return nil, err
		}
		// With the design back where the request found it, it is applied again.
		if stands || req.Graph != now {
			return a.doneBefore(p.Dir, made, stands)
		}
	}
	if req.Graph == "" {
		return nil, refused(refusedGraph, `apply takes the "graph" hash that the change was made for: forma change read and try give it`)
	}
	if err := committedGraph(p.Dir, true); err != nil {
		return nil, err
	}
	if err := a.sameGraph(p.Dir, req.Graph); err != nil {
		return nil, err
	}
	d, err := draw(h, p, req, a)
	defer d.remove()
	if err != nil {
		return nil, err
	}
	a.Applied = true
	if len(d.writes) == 0 {
		return a, nil
	}
	message := req.Message
	if message == "" {
		message = "Change the design"
		if req.Name != "" {
			message += ": " + req.Name
		}
	}
	if a.Commit, err = h.Install(p.Dir, message+"\n\n"+trailer, d.writes); err != nil {
		return nil, err
	}
	h.TellLinks(p)
	return a, a.sameGraph(p.Dir, "")
}

// A drawing is a change made in copies of a project's graph, and the files of
// the project folder that it writes.
type drawing struct {
	folder string // holds the copies
	writes []project.FileChange
}

func (d drawing) remove() {
	if d.folder != "" {
		os.RemoveAll(d.folder)
	}
}

// draw makes the change of req in a copy of the graph of p, which is committed,
// and says in a what it does. Nothing in p is written.
func draw(h project.Home, p project.Project, req changeRequest, a *changeAnswer) (d drawing, err error) {
	if len(req.Edits) == 0 && len(req.Links) == 0 && !req.Specs {
		return d, refused(refusedEdits, "the change holds no edit and no link")
	}
	if req.From != nil && len(req.Edits) == 0 {
		return d, refused(refusedEdits, "from states what edits add, and there is no edit")
	}
	if d.folder, err = os.MkdirTemp("", "forma-design-*"); err != nil {
		return d, err
	}
	before, after, base := filepath.Join(d.folder, "before"), filepath.Join(d.folder, "after"), filepath.Join(d.folder, "base")
	// The specs are those of the last commit: what a person has written over
	// one is not read, and is not written over.
	specs, err := project.FilesAtHead(p.Dir, units.SpecDir)
	if err != nil {
		return d, err
	}
	for _, to := range []string{before, after, base} {
		if err := arch.CopyGraph(filepath.Join(p.Dir, project.GraphDir), filepath.Join(to, project.GraphDir), atomicfile.Write); err != nil {
			return d, err
		}
		for file, data := range specs {
			if err := atomicfile.Write(filepath.Join(to, filepath.FromSlash(file)), data); err != nil {
				return d, err
			}
		}
	}
	was, err := designOf(before, "the project's graph")
	if err != nil {
		return d, err
	}
	for _, op := range req.Links {
		g, _, err := arch.Load(filepath.Join(after, project.GraphDir))
		if err != nil {
			return d, err
		}
		done, err := h.ChangeLink(p, g, op)
		if err != nil {
			return d, err
		}
		for _, other := range a.Links {
			if other.Node == done.Node && other.OtherProject == done.OtherProject && other.Item == done.Item {
				return d, refused(refusedLinks, "the link of %s to %s of %s is changed twice", done.NodeName, done.Item, done.OtherName)
			}
		}
		a.Links = append(a.Links, done)
	}
	if len(req.Edits) > 0 || slices.ContainsFunc(a.Links, func(l project.LinkDone) bool { return l.Do == project.LinkRemove }) {
		if strings.TrimSpace(req.Text) == "" || !slices.Contains(arch.Undos, req.Undo) {
			return d, refused(refusedEdits, "a change that edits a node or removes a link says why, in text, and what it costs to undo, one of %s", strings.Join(arch.Undos, ", "))
		}
		if err := d.edit(req, was, after, base, a); err != nil {
			return d, err
		}
	}
	now, err := designOf(after, "the changed graph")
	if err != nil {
		return d, err
	}
	a.Warnings = warningsOf(now.G)
	report, err := impact.Compare(was, now)
	var clash *units.CaseError
	if errors.As(err, &clash) {
		return d, refused(refusedEdits, "%v", clash)
	}
	if err != nil {
		return d, err
	}
	a.Impact = &report
	if req.Specs {
		set, err := builtUnits(after)
		if err != nil {
			return d, err
		}
		if _, _, err := writeSpecs(after, set); err != nil {
			return d, err
		}
	}
	if req.Green != nil {
		args := []string{"--json", after}
		if *req.Green != "" {
			args = append(args, *req.Green)
		}
		var said, problems bytes.Buffer
		if runGreen(args, &said, &problems) == ExitUsage {
			return d, refused(refusedEdits, "green: %s", strings.TrimSpace(problems.String()))
		}
		a.Green = json.RawMessage(bytes.ReplaceAll(said.Bytes(), []byte(after), []byte(p.Dir)))
	}
	if d.writes, err = differences(p.Dir, before, after); err != nil {
		return d, err
	}
	for _, f := range d.writes {
		a.Files = append(a.Files, f.Path)
		if path.Dir(f.Path) == units.SpecDir {
			a.Specs = append(a.Specs, f.Path)
		}
	}
	return d, nil
}

// edit makes the edits of req in the copy after, settles the records that they
// settle and keeps the change as an accepted proposal. was is the graph before,
// and base a copy of it for the difference.
func (d *drawing) edit(req changeRequest, was impact.Graph, after, base string, a *changeAnswer) error {
	graph := filepath.Join(after, project.GraphDir)
	report := changeReport{}
	from := ""
	var unplaced []arch.Span
	if req.From != nil {
		g, _, err := arch.Load(graph)
		if err != nil {
			return err
		}
		id, _, err := g.AddDrop(req.From.Name, "", []byte(req.From.Text))
		if err != nil {
			return err
		}
		from = id
		// The difference does not hold the drop, which both sides have.
		if err := os.CopyFS(filepath.Join(base, project.GraphDir, id), os.DirFS(filepath.Join(graph, id))); err != nil {
			return err
		}
	}
	g, _, err := arch.Load(graph)
	if err != nil {
		return err
	}
	if len(req.Edits) > 0 && from != "" {
		c, why, err := drawUp(g, g.ByID(from), editSet{Edits: req.Edits, Statements: req.From.Statements})
		defer os.RemoveAll(c.folder)
		if err != nil {
			return err
		}
		if why != "" {
			return refused(refusedEdits, "%s", why)
		}
		report.Items, unplaced = c.items, c.unplaced
		if err := replaceGraph(graph, filepath.Join(c.folder, project.GraphDir)); err != nil {
			return err
		}
	} else if len(req.Edits) > 0 {
		if _, err := g.ApplyEdits(req.Edits, atomicfile.Write); err != nil {
			return err
		}
	}
	baseline, err := designOf(base, "the project's graph")
	if err != nil {
		return err
	}
	changed, err := designOf(after, "the changed graph")
	if err != nil {
		return err
	}
	settled, folder, err := settle(baseline, changed, &report)
	defer os.RemoveAll(folder)
	if err != nil {
		return err
	}
	diff, err := arch.Difference(baseline.G, changed.G, settled.G)
	if err != nil {
		return err
	}
	if settled.G.Dir != changed.G.Dir {
		if err := replaceGraph(graph, settled.G.Dir); err != nil {
			return err
		}
	}
	// The proposal is added to what the graph is now, and accepted.
	now, err := designOf(after, "the changed graph")
	if err != nil {
		return err
	}
	id, name, err := addProposal(now.G, req, baseline, now, was, diff, from, report)
	if err != nil {
		return err
	}
	a.Proposal, a.Name = id, name
	g, _, err = arch.Load(graph)
	if err != nil {
		return err
	}
	n := g.ByID(id)
	src, err := os.ReadFile(n.File())
	if err != nil {
		return err
	}
	next, err := arch.SetStatus(src, arch.StatusAccepted, "", "", "")
	if err != nil {
		return err
	}
	if err := atomicfile.Write(n.File(), next); err != nil {
		return err
	}
	if from != "" {
		return markProcessed(g.ByID(from), unplaced)
	}
	return nil
}

// addProposal adds the change from base to now to g as an open proposal. Its
// report says what differs from was.
func addProposal(g *arch.Graph, req changeRequest, base, now, was impact.Graph, diff []byte, from string, report changeReport) (id, name string, err error) {
	rep, err := impact.Compare(was, now)
	var clash *units.CaseError
	if errors.As(err, &clash) {
		return "", "", refused(refusedEdits, "%v", clash)
	}
	if err != nil {
		return "", "", err
	}
	report.Forma, report.Version = "change-report", 1
	report.Lint, report.Impact = lintCounts{Warnings: warningsOf(now.G)}, rep
	change := arch.ChangeSet{Text: req.Text, Undo: req.Undo, From: from, Base: base.G, Changed: now.G, Diff: diff}
	if req.Name != "" {
		change.Name = g.FreeName(req.Name)
	}
	if change.Report, err = json.MarshalIndent(report, "", "  "); err != nil {
		return "", "", err
	}
	change.Report = append(change.Report, '\n')
	return g.AddProposal(change)
}

// designOf reads a copy of a graph, and refuses one with lint errors.
func designOf(folder, which string) (impact.Graph, error) {
	var said bytes.Buffer
	g, code, ok := openForImpact(folder, which, &said)
	switch {
	case ok:
		return g, nil
	case code == ExitProblems:
		problems, _, _ := strings.Cut(said.String(), "\nforma: ")
		return g, refused(refusedEdits, "%s has errors:\n%s", which, strings.ReplaceAll(problems, folder+string(filepath.Separator), ""))
	}
	return g, errors.New(strings.TrimSpace(said.String()))
}

func builtUnits(folder string) (*units.Set, error) {
	p, err := openGraphProject(folder)
	if err != nil {
		return nil, err
	}
	g, snap, err := p.readGraph()
	if err != nil {
		return nil, err
	}
	set, err := units.New(g, snap)
	var clash *units.CaseError
	if errors.As(err, &clash) {
		return nil, refused(refusedEdits, "%v", clash)
	}
	return set, err
}

// replaceGraph makes the graph folder to, a copy, what the folder from is.
func replaceGraph(to, from string) error {
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	return arch.CopyGraph(from, to, atomicfile.Write)
}

// differences lists the files of the project folder dir that a change writes:
// those of the graph and of the specs that differ between the two copies, and
// every spec that differs from the last commit.
func differences(dir, before, after string) ([]project.FileChange, error) {
	read := func(root string) (map[string][]byte, error) {
		out := map[string][]byte{}
		for _, under := range []string{project.GraphDir, units.SpecDir} {
			err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(under)), func(file string, e fs.DirEntry, err error) error {
				if err != nil || e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					if errors.Is(err, fs.ErrNotExist) {
						return nil
					}
					return err
				}
				rel, err := filepath.Rel(root, file)
				if err != nil {
					return err
				}
				data, err := os.ReadFile(file)
				if data == nil {
					data = []byte{}
				}
				out[filepath.ToSlash(rel)] = data
				return err
			})
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	old, err := read(before)
	if err != nil {
		return nil, err
	}
	next, err := read(after)
	if err != nil {
		return nil, err
	}
	var files []string
	for file := range old {
		files = append(files, file)
	}
	for file := range next {
		if _, had := old[file]; !had {
			files = append(files, file)
		}
	}
	sort.Strings(files)
	var out []project.FileChange
	for _, file := range files {
		a, had := old[file]
		b, has := next[file]
		if had == has && bytes.Equal(a, b) {
			continue
		}
		// What is there now: of a spec it may be something else than the last
		// commit's.
		now, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			now = nil
		case err != nil:
			return nil, err
		case now == nil:
			now = []byte{}
		}
		out = append(out, project.FileChange{Path: file, Before: now, After: b})
	}
	return out, nil
}

// proposeDesign keeps the edits as an open proposal, committed alone, and
// changes nothing of the design. It is made from the last commit: what the
// person has not committed is neither read nor touched.
func proposeDesign(h project.Home, p project.Project, req changeRequest) (*changeAnswer, error) {
	if req.Name == "" || len(req.Edits) == 0 || len(req.Links) > 0 || req.From != nil || req.Specs || req.Green != nil {
		return nil, refused(refusedEdits, "a proposal takes name, text, undo and edits, and nothing else but graph and message")
	}
	if strings.TrimSpace(req.Text) == "" || !slices.Contains(arch.Undos, req.Undo) {
		return nil, refused(refusedEdits, "a proposal says why, in text, and what it costs to undo, one of %s", strings.Join(arch.Undos, ", "))
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if project.CutShort(p.Dir) {
		return nil, project.CutShortError(p.Dir)
	}
	a := newAnswer(p)
	folder, err := os.MkdirTemp("", "forma-propose-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	head, err := project.FilesAtHead(p.Dir, project.GraphDir)
	if err != nil {
		return nil, err
	}
	before, after := filepath.Join(folder, "before"), filepath.Join(folder, "after")
	for _, to := range []string{before, after} {
		for file, data := range head {
			if strings.Contains(file, "/.") {
				continue
			}
			if err := atomicfile.Write(filepath.Join(to, filepath.FromSlash(file)), data); err != nil {
				return nil, err
			}
		}
	}
	// One of this name that is there is the answer, as the person has it now.
	there, _, err := arch.Load(filepath.Join(p.Dir, project.GraphDir))
	if err != nil {
		return nil, err
	}
	for _, n := range there.Nodes {
		if n.Kind == "proposal" && n.Name == req.Name {
			a.Proposal, a.Name, a.Existed = n.ID, n.Name, true
			if n.Manifest.Status == arch.StatusOpen {
				a.Commit, err = keepNode(p.Dir, n, "Propose: "+n.Name)
				if err != nil {
					return nil, err
				}
			}
			return a, a.sameGraph(p.Dir, "")
		}
	}
	// The hash change read gives is that of the files on disk, which may hold
	// what is not committed; the proposal is made from the last commit.
	wanted := req.Graph
	if disk, err := graphHash(p.Dir); err != nil {
		return nil, err
	} else if wanted == disk {
		wanted = ""
	}
	if err := a.sameGraph(before, wanted); err != nil {
		return nil, err
	}
	was, err := designOf(before, "the project's graph")
	if err != nil {
		return nil, err
	}
	g, _, err := arch.Load(filepath.Join(after, project.GraphDir))
	if err != nil {
		return nil, err
	}
	if _, err := g.ApplyEdits(req.Edits, atomicfile.Write); err != nil {
		return nil, err
	}
	changed, err := designOf(after, "the changed graph")
	if err != nil {
		return nil, err
	}
	report := changeReport{}
	settled, copied, err := settle(was, changed, &report)
	defer os.RemoveAll(copied)
	if err != nil {
		return nil, err
	}
	diff, err := arch.Difference(was.G, changed.G, settled.G)
	if err != nil {
		return nil, err
	}
	// The proposal goes into the graph as it was.
	kept := filepath.Join(folder, "kept")
	if err := arch.CopyGraph(filepath.Join(before, project.GraphDir), filepath.Join(kept, project.GraphDir), atomicfile.Write); err != nil {
		return nil, err
	}
	into, _, err := arch.Load(filepath.Join(kept, project.GraphDir))
	if err != nil {
		return nil, err
	}
	if other := into.FreeName(req.Name); other != req.Name {
		return nil, refused(refusedEdits, "the name %q is taken", req.Name)
	}
	id, name, err := addProposal(into, req, was, settled, was, diff, "", report)
	if err != nil {
		return nil, err
	}
	writes, err := differences(p.Dir, before, kept)
	if err != nil {
		return nil, err
	}
	a.Proposal, a.Name = id, name
	for _, f := range writes {
		a.Files = append(a.Files, f.Path)
	}
	message := req.Message
	if message == "" {
		message = "Propose: " + name
	}
	if a.Commit, err = h.Install(p.Dir, message, writes); err != nil {
		return nil, err
	}
	return a, nil
}

// keepNode commits the folder of one node of the graph of a project folder,
// and nothing else. It returns the commit, "" when there was nothing to commit.
func keepNode(folder string, n *arch.Node, message string) (string, error) {
	files := []string{path.Join(project.GraphDir, n.ID, arch.NodeManifestFile)}
	for _, f := range n.Manifest.Files {
		files = append(files, path.Join(project.GraphDir, n.ID, f.Path))
	}
	// Only a node that was written and not yet committed: what a person has
	// since done to one is theirs to commit.
	if _, sum, err := project.AtHead(folder, files[0]); err != nil || sum != patch.None {
		return "", err
	}
	was := project.Head(folder)
	if err := project.CommitFiles(folder, message, files...); err != nil {
		return "", err
	}
	if now := project.Head(folder); now != was {
		return now, nil
	}
	return "", nil
}

// committing is the project folder that root names, for a command that commits
// what it writes: it fails before anything is written when git could not. It is
// "" when nothing is to be committed.
func committing(commit bool, root string) (string, error) {
	if !commit {
		return "", nil
	}
	folder, ok, err := projectFolderOf(root)
	if err == nil && !ok {
		err = fmt.Errorf("--commit is for the graph of a project folder, and %s is in none", root)
	}
	if err == nil {
		err = canAccept(folder)
	}
	return folder, err
}

// keepNamed is keepNode for the node with the ID in the graph folder dir.
func keepNamed(folder, dir, id, message string) (string, error) {
	g, _, err := arch.Load(dir)
	if err != nil {
		return "", err
	}
	n, err := g.Resolve(id)
	if err != nil {
		return "", err
	}
	return keepNode(folder, n, message)
}

// A readNode is a node as forma change read gives it.
type readNode struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Kind     string          `json:"kind"`
	Manifest json.RawMessage `json:"manifest"`
	Text     string          `json:"text"`
}

type readAnswer struct {
	Forma       string     `json:"forma"` // "change-read"
	Version     int        `json:"version"`
	Project     string     `json:"project"`
	Folder      string     `json:"folder"`
	Graph       string     `json:"graph"`
	Commit      string     `json:"commit"`
	Uncommitted bool       `json:"uncommitted"`
	Nodes       []readNode `json:"nodes"`
}

// runChangeRead gives what a change may be drawn from: the graph's hash and
// the manifest and text of its nodes, or of those named.
func runChangeRead(args []string, out, errw io.Writer) int {
	set := newFlags("change read", "", errw)
	named := projectFlag(set)
	var only multi
	set.Var(&only, "node", "a `node` to give, by ID or name; may be given more than once (default: every node)")
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		set.Usage()
		return ExitUsage
	}
	_, p, code := changeProject(*named, errw)
	if code != ExitOK {
		return code
	}
	a, err := readDesign(p, only)
	if err != nil {
		return answerChange(nil, err, out, errw)
	}
	return writeAnswer(a, out, errw)
}

func readDesign(p project.Project, only []string) (readAnswer, error) {
	a := readAnswer{Forma: "change-read", Version: 1, Project: p.ID, Folder: p.Dir, Commit: project.Head(p.Dir), Nodes: []readNode{}}
	var err error
	if a.Uncommitted, err = project.Uncommitted(p.Dir, project.GraphDir); err != nil {
		return a, err
	}
	if a.Graph, err = graphHash(p.Dir); err != nil {
		return a, err
	}
	g, _, err := arch.Load(filepath.Join(p.Dir, project.GraphDir))
	if err != nil {
		return a, err
	}
	nodes := g.Nodes
	if len(only) > 0 {
		nodes = nil
		for _, ref := range only {
			n, err := g.Resolve(ref)
			if err != nil {
				return a, refused(refusedEdits, "%v", err)
			}
			nodes = append(nodes, n)
		}
	}
	for _, n := range nodes {
		raw, err := os.ReadFile(n.File())
		if err != nil {
			return a, err
		}
		if !json.Valid(raw) {
			return a, refused(refusedEdits, "%s is not JSON", n.File())
		}
		text, err := n.Prose()
		if err != nil {
			return a, err
		}
		a.Nodes = append(a.Nodes, readNode{n.ID, n.Path, n.Kind, raw, text})
	}
	return a, nil
}

// settled ends a change of the folder that was cut short, for a reader: it
// does not wait for a command that is at work, and fails while the folder may
// be half changed.
func settled(folder string, errw io.Writer) error {
	if !project.CutShort(folder) {
		return nil
	}
	h, err := project.DefaultHome()
	if err != nil {
		return err
	}
	note, err := h.RecoverIfFree(folder)
	if note != "" {
		fmt.Fprintln(errw, "forma:", note)
	}
	return err
}

// recoverProjects ends the changes of projects of the home that were cut short,
// before a command reads them.
func recoverProjects(errw io.Writer) {
	h, err := project.DefaultHome()
	if err != nil {
		return // the command says so where it needs the home
	}
	notes, err := h.RecoverAll()
	for _, note := range notes {
		fmt.Fprintln(errw, "forma:", note)
	}
	if err != nil {
		fmt.Fprintln(errw, "forma:", err)
	}
}

// runLinkReplace replaces one link of a node by links to the items that took
// its item's place, or with none removes it, as one change.
func runLinkReplace(args []string, out, errw io.Writer) int {
	set := newFlags("link replace", "<node> <other project> <old item> [<new item>...]", errw)
	named := projectFlag(set)
	try := set.Bool("try", false, "say what it would do, and change nothing")
	at := set.String("at", "", "the `commit` of the other project that was looked at: refused when it has another")
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) < 3 {
		set.Usage()
		return ExitUsage
	}
	h, p, code := changeProject(*named, errw)
	if code != ExitOK {
		return code
	}
	node, other, old, next := pos[0], pos[1], pos[2], pos[3:]
	a, err := replaceLink(h, p, node, other, old, next, *at, *try)
	return answerChange(a, err, out, errw)
}

func replaceLink(h project.Home, p project.Project, node, other, old string, next []string, at string, try bool) (*changeAnswer, error) {
	g, _, err := arch.Load(filepath.Join(p.Dir, project.GraphDir))
	if err != nil {
		return nil, err
	}
	n, err := g.Resolve(node)
	if err != nil {
		return nil, refused(refusedLinks, "%v", err)
	}
	key := strings.Join(append([]string{"link replace", n.ID, other, old, at}, next...), "\x00")
	// The old link says how the new ones follow. It is read here, and found
	// again when the change is made: the graph's hash, read first, ties them.
	graph, err := graphHash(p.Dir)
	if err != nil {
		return nil, err
	}
	held, err := h.Links(p.ID)
	if err != nil {
		return nil, err
	}
	var found []project.LinkStatus
	for _, l := range held.Links {
		if l.Node == n.ID && (l.OtherProject == other || l.OtherName == other) && (l.Item == old || slices.Contains(l.ItemNames, old)) {
			found = append(found, l)
		}
	}
	if len(found) != 1 {
		// Asked again after it was done.
		if len(found) == 0 && !try && !project.CutShort(p.Dir) {
			trailer, err := changeRequest{key: key}.trailer()
			if err != nil {
				return nil, err
			}
			made, stands, err := project.MadeBefore(p.Dir, trailer)
			if err != nil {
				return nil, err
			}
			if made != "" {
				return newAnswer(p).doneBefore(p.Dir, made, stands)
			}
		}
		return nil, refused(refusedLinks, "%s has %d links to %q of %q", n.Path, len(found), old, other)
	}
	l := found[0]
	name := l.Item
	if len(l.ItemNames) > 0 {
		name = strings.Join(l.ItemNames, ", ")
	}
	req := changeRequest{key: key, Graph: graph, Undo: "cheap", Message: fmt.Sprintf("Replace the link of %s to %s of %s", n.Path, name, l.OtherName)}
	req.Text = fmt.Sprintf("Removes the link of %s to %s of project %s", n.Path, name, l.OtherName)
	for _, item := range next {
		req.Links = append(req.Links, project.LinkOp{Do: project.LinkAdd, Node: n.ID, Project: l.OtherProject, Item: item,
			Pin: l.Follow == arch.FollowPinned, At: at})
	}
	if len(next) > 0 {
		req.Text += ", which " + strings.Join(next, ", ") + " replaces."
	} else {
		req.Text += ", which nothing replaces."
	}
	req.Links = append(req.Links, project.LinkOp{Do: project.LinkRemove, Node: n.ID, Project: l.OtherProject, Item: l.Item})
	if try {
		return tryDesign(h, p, req)
	}
	return applyDesign(h, p, req)
}
