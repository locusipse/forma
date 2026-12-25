package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/store"
)

// A graphProject is a project folder with a graph in it and the two
// databases beside the graph.
type graphProject struct {
	root  string // the project folder; the databases are in root/.forma
	dir   string // the graph folder, which holds the node folders
	views string // the folder of the view in place of root/.forma, or ""
}

// openGraphProject finds the graph of the folder named. The project folder is
// that folder, or its parent when the folder named is the graph folder
// itself (a folder called graph that holds node folders), so naming the project
// and naming its graph folder use the same databases.
func openGraphProject(named string) (graphProject, error) {
	dir, err := arch.Dir(named)
	if err != nil {
		return graphProject{}, err
	}
	root := named
	if dir == named {
		if parent, ok := graphFolderParent(named); ok {
			root = parent
		}
	}
	return graphProject{root: root, dir: dir}, nil
}

func (p graphProject) viewPath() string {
	if p.views != "" {
		return filepath.Join(p.views, store.ViewFile)
	}
	return filepath.Join(p.root, store.Folder, store.ViewFile)
}

func (p graphProject) notesPath() string {
	return filepath.Join(p.root, store.Folder, store.NotesFile)
}

func (p graphProject) resultsPath() string {
	return filepath.Join(p.root, store.Folder, store.ResultsFile)
}

func (p graphProject) evalsPath() string {
	return filepath.Join(p.root, filepath.FromSlash(store.EvalsPath))
}

// load reads the graph into the rows of the view. A graph with lint errors
// is not read: its problems are written to errw, followed by what then does
// not happen (such as "the view is not built"), and ok is false.
func (p graphProject) load(errw io.Writer, refusal string) (snap store.Snapshot, code int, ok bool) {
	_, snap, code, ok = p.loadRefusing(refusal, errw)
	return snap, code, ok
}

// loadClean is load for a command that also needs the graph itself: what
// names what is not built (such as "the specs"), and the last line says it
// is not built.
func (p graphProject) loadClean(what string, errw io.Writer) (g *arch.Graph, snap store.Snapshot, code int, ok bool) {
	return p.loadRefusing(what+" is not built", errw)
}

func (p graphProject) loadRefusing(refusal string, errw io.Writer) (g *arch.Graph, snap store.Snapshot, code int, ok bool) {
	g, snap, err := p.readGraph()
	var refused *lintErrors
	switch {
	case errors.As(err, &refused):
		refused.report(errw, refusal)
		return nil, snap, ExitProblems, false
	case err != nil:
		return nil, snap, fail(errw, err), false
	}
	return g, snap, ExitOK, true
}

// A lintErrors is the refusal of a graph that has lint errors: every problem
// it has, warnings too, and how many of each.
type lintErrors struct {
	problems         []diag.Problem
	errors, warnings int
}

func (e *lintErrors) Error() string {
	return fmt.Sprintf("the graph has errors (%d errors, %d warnings)", e.errors, e.warnings)
}

// report writes the problems, one per line, the counts, and what then does
// not happen, such as "the view is not built".
func (e *lintErrors) report(errw io.Writer, refusal string) {
	for _, pr := range e.problems {
		fmt.Fprintln(errw, pr)
	}
	fmt.Fprintf(errw, "%d errors, %d warnings\nforma: the graph has errors, so %s\n", e.errors, e.warnings, refusal)
}

// readGraph reads the graph and derives the rows of the view from it. A graph
// with lint errors is not derived: the error is a *lintErrors.
func (p graphProject) readGraph() (*arch.Graph, store.Snapshot, error) {
	hash, err := store.GraphHash(p.dir)
	if err != nil {
		return nil, store.Snapshot{}, err
	}
	g, problems, err := arch.Load(p.dir)
	if err != nil {
		return nil, store.Snapshot{}, err
	}
	refused := &lintErrors{problems: problems}
	for _, pr := range problems {
		if pr.Severity == diag.Error {
			refused.errors++
		} else {
			refused.warnings++
		}
	}
	if refused.errors > 0 {
		return nil, store.Snapshot{}, refused
	}
	snap, err := store.Derive(g, problems, hash)
	if err != nil {
		return nil, store.Snapshot{}, err
	}
	return g, snap, nil
}

// buildView reads the graph and writes the view from it, with the last
// results file that was loaded, if there is one; a damaged copy is warned
// about and left in place, and the view is built without results. A graph with lint errors is
// not built: its problems are written to errw and ok is false.
func (p graphProject) buildView(errw io.Writer) (snap store.Snapshot, code int, ok bool) {
	_, snap, code, ok = p.loadRefusing("the view is not built", errw)
	if !ok {
		return snap, code, false
	}
	if err := p.writeView(snap, errw); err != nil {
		return snap, fail(errw, err), false
	}
	return snap, ExitOK, true
}

// writeView writes the view from the rows of a graph and the last results
// file that was loaded, if there is one. A damaged copy is warned about on
// errw and left in place, and the view is built without results.
func (p graphProject) writeView(snap store.Snapshot, errw io.Writer) error {
	var results *store.Results
	if data, err := os.ReadFile(p.resultsPath()); err == nil {
		var bad []string
		if results, bad = store.ParseResults(data); results == nil {
			fmt.Fprintf(errw, "forma: warning: %s is damaged (%s), so the view is built without results and every eval is unknown; load a results file with forma results to replace it\n",
				p.resultsPath(), strings.Join(bad, "; "))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return store.BuildViewWith(p.viewPath(), snap, results)
}

// ensureView builds the view when there is none or the graph files have
// changed since it was built, and gives the hash of the files it answers
// for. When it built the view it also gives the rows it was built from.
// A graph with lint errors is not built: the error is a *lintErrors.
func (p graphProject) ensureView(errw io.Writer) (hash string, built *store.Snapshot, err error) {
	hash, err = store.GraphHash(p.dir)
	if err != nil {
		return "", nil, err
	}
	if store.Current(p.viewPath(), hash) {
		return hash, nil, nil
	}
	_, snap, err := p.readGraph()
	if err != nil {
		return "", nil, err
	}
	if err := p.writeView(snap, errw); err != nil {
		return "", nil, err
	}
	return snap.Hash, &snap, nil
}

// ensureRows is ensureView for a caller that needs the rows as well: it gives
// the rows of the graph that the view answers for. have, the rows of an
// earlier call, is kept when the files are unchanged and the view is
// current; otherwise the graph is read once and the view is built from that
// reading, so the rows and the view have one hash. A graph with lint errors
// is not built: the error is a *lintErrors.
func (p graphProject) ensureRows(have *store.Snapshot, errw io.Writer) (store.Snapshot, error) {
	hash, err := store.GraphHash(p.dir)
	if err != nil {
		return store.Snapshot{}, err
	}
	if have != nil && have.Hash == hash && store.Current(p.viewPath(), hash) {
		return *have, nil
	}
	_, snap, err := p.readGraph()
	if err != nil {
		return store.Snapshot{}, err
	}
	if err := p.writeView(snap, errw); err != nil {
		return store.Snapshot{}, err
	}
	return snap, nil
}

// errViewMoved says the view was built from other files than the ones a
// query was made current for.
var errViewMoved = errors.New("the view was built from other files")

// queryViewOf is queryView on a view that must be the one built from the
// graph with the hash given: errViewMoved when it is not.
func (p graphProject) queryViewOf(hash, name string, args ...string) ([]byte, error) {
	v, err := store.OpenView(p.viewPath())
	if err != nil {
		return nil, err
	}
	defer v.Close()
	if built, err := v.Meta("graph_hash"); err != nil {
		return nil, err
	} else if built != hash {
		return nil, errViewMoved
	}
	return v.Query(name, args...)
}

// queryView runs one named query on the view that ensureView has made
// current, and returns its answer as JSON. The errors of the query are the
// store's: ErrUsage, ErrNotFound and ErrWrongKind.
func (p graphProject) queryView(name string, args ...string) ([]byte, error) {
	v, err := store.OpenView(p.viewPath())
	if err != nil {
		return nil, err
	}
	defer v.Close()
	return v.Query(name, args...)
}

// runView rebuilds the view from the graph files.
func runView(args []string, out, errw io.Writer) int {
	fs := newFlags("view", "[dir]", errw)
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		fs.Usage()
		return ExitUsage
	}
	root := "."
	if len(pos) == 1 {
		root = pos[0]
	}
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	snap, code, ok := p.buildView(errw)
	if !ok {
		return code
	}
	fmt.Fprintf(out, "wrote %s: %d nodes, %d edges, %d evals, %d gaps\n",
		p.viewPath(), len(snap.Nodes), len(snap.Edges), len(snap.Evals), len(snap.Gaps))
	return ExitOK
}

func queryUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: forma query [dir] <name> [arguments]")
	fmt.Fprintln(w)
	for _, q := range store.Queries {
		fmt.Fprintf(w, "  %-12s %-20s %s\n", q.Name, q.Args, q.Summary)
	}
}

// runQuery runs one named query on the view and prints its answer as JSON.
// It builds the view first when there is none or the graph files have
// changed since it was built.
func runQuery(args []string, out, errw io.Writer) int {
	fs := newFlags("query", "[dir] <name> [arguments]", errw)
	fs.Usage = func() { queryUsage(errw) }
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root := "."
	if len(pos) > 1 {
		if _, isQuery := store.QuerySpecOf(pos[0]); !isQuery {
			root, pos = pos[0], pos[1:]
		}
	}
	if len(pos) == 0 {
		queryUsage(errw)
		return ExitUsage
	}
	name, qargs := pos[0], pos[1:]
	if _, isQuery := store.QuerySpecOf(name); !isQuery {
		fmt.Fprintf(errw, "forma: %q is not a query\n\n", name)
		queryUsage(errw)
		return ExitUsage
	}
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	_, _, err = p.ensureView(errw)
	var refused *lintErrors
	if errors.As(err, &refused) {
		refused.report(errw, "the view is not built")
		return ExitProblems
	}
	if err != nil {
		return fail(errw, err)
	}
	b, err := p.queryView(name, qargs...)
	switch {
	case errors.Is(err, store.ErrUsage):
		fmt.Fprintf(errw, "forma: %v\n\n", err)
		queryUsage(errw)
		return ExitUsage
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrWrongKind):
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	case err != nil:
		return fail(errw, err)
	}
	out.Write(b)
	return ExitOK
}

func noteUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: forma note [dir] add <ending> <text>")
	fmt.Fprintln(w, "       forma note [dir] list [<ending>]")
	fmt.Fprintln(w, "       forma note [dir] export")
}

// runNote adds, lists and exports the notes of a project's nodes.
func runNote(args []string, out, errw io.Writer) int {
	fs := newFlags("note", "[dir] add|list|export ...", errw)
	fs.Usage = func() { noteUsage(errw) }
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root := "."
	if len(pos) > 0 && !isNoteVerb(pos[0]) {
		root, pos = pos[0], pos[1:]
	}
	if len(pos) == 0 || !isNoteVerb(pos[0]) {
		noteUsage(errw)
		return ExitUsage
	}
	verb, rest := pos[0], pos[1:]
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	g, problems, err := arch.Load(p.dir)
	if err != nil {
		return fail(errw, err)
	}
	hasErrors := false
	for _, pr := range problems {
		hasErrors = hasErrors || pr.Severity == diag.Error
	}
	switch verb {
	case "add":
		if len(rest) < 2 {
			noteUsage(errw)
			return ExitUsage
		}
		note, n, err := addNote(p, g, rest[0], strings.Join(rest[1:], " "))
		var bad *refError
		if errors.As(err, &bad) {
			fmt.Fprintf(errw, "forma: %v\n", err)
			return ExitProblems
		}
		if err != nil {
			return fail(errw, err)
		}
		fmt.Fprintf(out, "note %d on %s %s\n", note.ID, arch.Short(n.ID), n.Path)
		return ExitOK
	case "list", "export":
		if (verb == "export" && len(rest) != 0) || len(rest) > 1 {
			noteUsage(errw)
			return ExitUsage
		}
		ref := ""
		if len(rest) == 1 {
			ref = rest[0]
		}
		all, err := readNotes(p, g, hasErrors, errw)
		if err != nil {
			return fail(errw, err)
		}
		shown, err := notesOf(g, all, ref)
		if err != nil {
			fmt.Fprintf(errw, "forma: %v\n", err)
			return ExitProblems
		}
		if verb == "export" {
			if shown == nil {
				shown = []store.Note{}
			}
			b, err := store.EncodeJSON(shown)
			if err != nil {
				return fail(errw, err)
			}
			out.Write(b)
			return ExitOK
		}
		for _, n := range shown {
			name, flag := "-", "-"
			if node := nodeByID(g, n.Node); node != nil {
				name = node.Path
			}
			if n.Orphaned {
				flag = "orphaned"
			}
			text := strings.ReplaceAll(n.Text, "\n", `\n`)
			fmt.Fprintf(out, "%d\t%s\t%s\t%s\t%s\t%s\n", n.ID, arch.Short(n.Node), name, n.At, flag, text)
		}
		return ExitOK
	}
	return ExitUsage
}

func isNoteVerb(s string) bool { return s == "add" || s == "list" || s == "export" }

func nodeByID(g *arch.Graph, id string) *arch.Node {
	for _, n := range g.ByEnding(id) {
		if n.ID == id {
			return n
		}
	}
	return nil
}

// A refError is a reference that names no node, or one that cannot take a
// note: a mistake of the caller, not a failure of the program.
type refError struct{ msg string }

func (e *refError) Error() string { return e.msg }

// addNote writes a note on the node a reference names.
func addNote(p graphProject, g *arch.Graph, ref, text string) (store.Note, *arch.Node, error) {
	n, err := g.Resolve(ref)
	if err != nil {
		return store.Note{}, nil, &refError{err.Error()}
	}
	if n.ID == "" {
		return store.Note{}, nil, &refError{fmt.Sprintf("%q has no id; run forma fmt first", n.Path)}
	}
	notes, err := store.OpenNotes(p.notesPath())
	if err != nil {
		return store.Note{}, nil, err
	}
	defer notes.Close()
	note, err := notes.Add(n.ID, text, time.Now())
	return note, n, err
}

// notesOf picks the notes of the node a reference names, or every note when
// the reference is empty.
func notesOf(g *arch.Graph, all []store.Note, ref string) ([]store.Note, error) {
	if ref == "" {
		return all, nil
	}
	id, err := noteNode(g, all, ref)
	if err != nil {
		return nil, &refError{err.Error()}
	}
	var shown []store.Note
	for _, n := range all {
		if n.Node == id {
			shown = append(shown, n)
		}
	}
	return shown, nil
}

// readNotes flags the notes of nodes the graph no longer has, and
// returns every note. With no notes file there are none, and none is made.
// A graph with errors may have lost nodes (a file that does not parse
// contributes none), so then nothing is flagged: the flags stay as they are
// and a warning on warn says the graph has errors.
func readNotes(p graphProject, g *arch.Graph, hasErrors bool, warn io.Writer) ([]store.Note, error) {
	if _, err := os.Stat(p.notesPath()); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	notes, err := store.OpenNotes(p.notesPath())
	if err != nil {
		return nil, err
	}
	defer notes.Close()
	if hasErrors {
		fmt.Fprintln(warn, "forma: warning: the graph has errors, so the notes are not checked against it; run forma lint")
		return notes.List("")
	}
	live := map[string]bool{}
	for _, n := range g.Nodes {
		if n.ID != "" {
			live[n.ID] = true
		}
	}
	if err := notes.Reconcile(live); err != nil {
		return nil, err
	}
	return notes.List("")
}

// noteNode finds the full ID a reference names for listing notes: a node of
// the graph, or else a node the notes have and the graph no longer has.
func noteNode(g *arch.Graph, notes []store.Note, ref string) (string, error) {
	if n, err := g.Resolve(ref); err == nil {
		return n.ID, nil
	}
	found := map[string]bool{}
	for _, n := range notes {
		if arch.IDMatches(n.Node, ref) {
			found[n.Node] = true
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no node or note has a name or an ID ending %q", ref)
	case 1:
		for id := range found {
			return id, nil
		}
	}
	return "", fmt.Errorf("%q ends the IDs of more than one node with notes", ref)
}
