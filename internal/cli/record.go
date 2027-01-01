package cli

import (
	"bytes"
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
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/patch"
	"github.com/locusipse/forma/internal/project"
)

// recordMoves are the moves of a record's status that the program makes, by
// kind and from the status the record has. Any other move is refused.
var recordMoves = arch.RecordMoves

// runRecord moves a record to another status by rewriting the status in its
// manifest and nothing else the file holds, and for a decision the one key
// that names its successor, and for a question the one key that holds its
// answer. It commits nothing but an accepted change in a project folder. With
// --since it moves nothing: it lists the records whose status changed since a commit.
func runRecord(args []string, out, errw io.Writer) int {
	fs := newFlags("record", "[--answer <option>] [--notes <text>] [--if-hash <hash>] [--commit] [--git <json>] [dir] <ref> <status>\n   or: forma record --ready [--git <json>] [dir]\n   or: forma record --since <commit> [--json] [dir]", errw)
	by := fs.String("by", "", "for a decision moved to superseded: the decision that replaces it, which the manifest then names")
	answer := fs.String("answer", "", "for a question moved to answered: the option chosen, word for word, which the manifest then holds")
	notes := fs.String("notes", "", "for a proposal moved to rejected: why it is sent back, which the manifest then holds")
	ifHash := fs.String("if-hash", "", "move the record only while it has this hash, which forma query record gives")
	users := fs.String("git", "", gitUsage)
	commit := fs.Bool("commit", false, "for the graph of a project folder: commit the record's own files with its move; an accepted change is committed without it")
	ready := fs.Bool("ready", false, "move nothing: fail if a change accepted in dir could not be committed there; takes no <ref> <status>")
	since := fs.String("since", "", "list the records that changed status since this commit, as git holds the graph there; moves nothing, takes no <ref> <status>")
	asJSON := fs.Bool("json", false, "with --since: write the rows as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if *since != "" {
		if *by != "" || *answer != "" || *notes != "" || *ifHash != "" || *users != "" || *ready || len(pos) > 1 {
			fmt.Fprintln(errw, "forma: --since lists records and moves none: it takes no <ref> <status>, no --by, no --answer, no --notes and no --if-hash")
			fs.Usage()
			return ExitUsage
		}
		root := "."
		if len(pos) == 1 {
			root = pos[0]
		}
		return listRecordsSince(root, *since, *asJSON, out, errw)
	}
	if *asJSON {
		fmt.Fprintln(errw, "forma: --json goes with --since")
		fs.Usage()
		return ExitUsage
	}
	if err := gitUsers(*users); err != nil {
		return fail(errw, err)
	}
	if *ready {
		if *by != "" || *answer != "" || *notes != "" || *ifHash != "" || len(pos) > 1 {
			fmt.Fprintln(errw, "forma: --ready moves no record: it takes [dir] and --git")
			fs.Usage()
			return ExitUsage
		}
		root := "."
		if len(pos) == 1 {
			root = pos[0]
		}
		folder, ok, err := projectFolderOf(root)
		if err == nil && ok {
			err = canAccept(folder)
		}
		if err != nil {
			return fail(errw, err)
		}
		return ExitOK
	}
	root, ref, status := ".", "", ""
	switch len(pos) {
	case 2:
		ref, status = pos[0], pos[1]
	case 3:
		root, ref, status = pos[0], pos[1], pos[2]
	default:
		fs.Usage()
		return ExitUsage
	}
	dir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	move := func() int { return moveRecord(dir, ref, status, *by, *answer, *notes, *ifHash, out, errw) }
	// A queue asks again for a move that was cut off: a record that is where it
	// should be is not moved, and what of it no commit holds is committed.
	there := func(n *arch.Node) bool {
		m := n.Manifest
		return *by == "" && *notes == "" && m.Status == status && (*answer == "" || m.Answer == *answer)
	}
	folder, ok, err := projectFolderOf(root)
	if err != nil {
		return fail(errw, err)
	}
	if ok && status == arch.StatusAccepted {
		plain := *by == "" && *answer == "" && *notes == "" && *ifHash == ""
		commitAlone := there
		if !*commit {
			commitAlone = nil
		}
		return acceptInProject(folder, ref, plain, commitAlone, move, out, errw)
	}
	if *commit {
		if !ok {
			fmt.Fprintln(errw, "forma: --commit is for the graph of a project folder")
			return ExitUsage
		}
		return moveAndCommit(folder, ref, there, move, out, errw)
	}
	return move()
}

// moveAndCommit moves a record of the graph of a project folder and commits the
// record's own files, its manifest and the files that lists, and nothing else.
// Nothing is moved when git could not commit it.
func moveAndCommit(folder, ref string, there func(*arch.Node) bool, move func() int, out, errw io.Writer) int {
	h, err := project.DefaultHome()
	if err != nil {
		return fail(errw, err)
	}
	unlock, err := h.Lock()
	if err != nil {
		return fail(errw, err)
	}
	defer unlock()
	g, _, err := arch.Load(filepath.Join(folder, project.GraphDir))
	if err != nil {
		return fail(errw, err)
	}
	n, err := g.Resolve(ref)
	if err != nil {
		return move() // which says why
	}
	return commitMove(folder, n, there(n), move, out, errw)
}

// commitMove is moveAndCommit for a record that is found, with the home locked.
// One that is there already is only committed.
func commitMove(folder string, n *arch.Node, there bool, move func() int, out, errw io.Writer) int {
	if err := canAccept(folder); err != nil {
		return fail(errw, err)
	}
	own := []string{path.Join(project.GraphDir, n.ID, arch.NodeManifestFile)}
	for _, f := range n.Manifest.Files {
		own = append(own, path.Join(project.GraphDir, n.ID, f.Path))
	}
	defer project.HoldSignals()()
	if there {
		dirty := false
		for _, file := range own {
			differs, err := project.Differs(folder, file)
			if err != nil {
				return fail(errw, err)
			}
			dirty = dirty || differs
		}
		if !dirty {
			fmt.Fprintf(out, "%s is %s and committed already: nothing to commit\n", n.Path, n.Manifest.Status)
			return ExitOK
		}
	} else if code := move(); code != ExitOK {
		return code
	}
	status := "record"
	if moved, _, err := arch.Load(filepath.Join(folder, project.GraphDir)); err == nil && moved.ByID(n.ID) != nil {
		status = moved.ByID(n.ID).Manifest.Status
	}
	message := strings.ToUpper(status[:1]) + status[1:] + ": " + n.Name
	if err := project.CommitFiles(folder, message, own...); err != nil {
		return fail(errw, fmt.Errorf("%s is %s and not committed: %w; commit %s in %s", n.Path, status, err, strings.Join(own, ", "), folder))
	}
	fmt.Fprintf(out, "committed in %s: %s\n", folder, message)
	return ExitOK
}

// projectFolderOf is the project folder whose graph root names, if it is one.
// A change accepted in one is committed there.
func projectFolderOf(root string) (folder string, ok bool, err error) {
	dir, err := arch.Dir(root)
	if err != nil {
		return "", false, err
	}
	graph, err := filepath.Abs(dir)
	if err != nil {
		return "", false, err
	}
	folder = filepath.Dir(graph)
	return folder, filepath.Base(graph) == project.GraphDir && project.IsFolder(folder), nil
}

// canAccept fails when git could not commit a change in a project folder: it
// does not run, the folder is no repository or nobody is there to commit as.
func canAccept(folder string) error {
	if _, err := project.Uncommitted(folder, project.GraphDir); err != nil {
		return err
	}
	if err := project.InProgress(folder); err != nil {
		return err
	}
	return project.CanCommit(folder)
}

// acceptInProject accepts a proposal of the graph of a project folder and
// commits the files of its change with the proposal, and nothing else there.
// Nothing is applied when git could not commit it. A proposal that is accepted
// already, with no flag given, has what is left of it committed.
func acceptInProject(folder, ref string, plain bool, there func(*arch.Node) bool, move func() int, out, errw io.Writer) int {
	h, err := project.DefaultHome()
	if err != nil {
		return fail(errw, err)
	}
	unlock, err := h.Lock()
	if err != nil {
		return fail(errw, err)
	}
	defer unlock()
	g, _, err := arch.Load(filepath.Join(folder, project.GraphDir))
	if err != nil {
		return fail(errw, err)
	}
	n, err := g.Resolve(ref)
	if err != nil || !n.HasChange() {
		if there != nil && err == nil {
			return commitMove(folder, n, there(n), move, out, errw)
		}
		return move() // no change is applied
	}
	applied := plain && n.Manifest.Status == arch.StatusAccepted || there != nil && there(n)
	if !applied && n.Manifest.Status != arch.StatusOpen {
		return move()
	}
	files, err := n.Change()
	if err != nil {
		return fail(errw, err)
	}
	// The proposal's own files and not its folder: what else lies there, which
	// perhaps only the person's ignore file hides, is not Forma's to commit.
	own := []string{path.Join(project.GraphDir, n.ID, arch.NodeManifestFile)}
	for _, f := range n.Manifest.Files {
		own = append(own, path.Join(project.GraphDir, n.ID, f.Path))
	}
	message := "Accept: " + n.Name
	notCommitted := func(err error) int {
		return fail(errw, fmt.Errorf("the change of %s is applied and not committed: %w; mend that, then run forma record %s accepted in %s",
			n.Path, err, project.ShellWord(n.ID), folder))
	}
	var paths []string
	if applied {
		if err := canAccept(folder); err != nil {
			return notCommitted(err)
		}
		left, unknown, err := leftOf(folder, own, files)
		if err != nil {
			return notCommitted(err)
		}
		if len(unknown) > 0 {
			return fail(errw, fmt.Errorf("%s is accepted, and the last commit does not hold what its change made of %s, nor can that be committed "+
				"from what is on disk: nothing is committed. If you or a later commit changed these on purpose, there is nothing to do; "+
				"else make them what %s shows and run forma record %s accepted in %s",
				n.Path, strings.Join(unknown, ", "), path.Join(project.GraphDir, n.ID), project.ShellWord(n.ID), folder))
		}
		if drop, ok, err := dropMarked(folder, g, n); err != nil {
			return notCommitted(err)
		} else if ok {
			left = append(left, drop)
		}
		if len(left) == 0 {
			fmt.Fprintf(out, "%s is accepted and committed already: nothing to commit\n", n.Path)
			return ExitOK
		}
		paths = left
		defer project.HoldSignals()()
	} else {
		if err := canAccept(folder); err != nil {
			return fail(errw, err)
		}
		paths = own
		for _, f := range files {
			paths = append(paths, path.Join(project.GraphDir, f.Path))
		}
		defer project.HoldSignals()()
		// Read before the move: it is what proposing left of the drop.
		drop, ok, err := dropMarked(folder, g, n)
		if err != nil {
			return fail(errw, err)
		}
		if ok {
			paths = append(paths, drop)
		}
		if code := move(); code != ExitOK {
			return code
		}
	}
	if err := project.CommitFiles(folder, message, paths...); err != nil {
		return notCommitted(err)
	}
	fmt.Fprintf(out, "committed in %s: %s\n", folder, message)
	return ExitOK
}

// dropMarked is the manifest of the drop that a change set was made from, when
// the one thing in it that the last commit does not hold is that proposing
// marked it processed: that goes with the accepted change. A drop that no commit
// holds, or that somebody changed in any other way, is theirs to commit.
func dropMarked(folder string, g *arch.Graph, proposal *arch.Node) (file string, ok bool, err error) {
	drop := g.ByID(proposal.Manifest.From)
	if drop == nil || drop.Kind != arch.DropKind {
		return "", false, nil
	}
	file = path.Join(project.GraphDir, drop.ID, arch.NodeManifestFile)
	held, sum, err := project.AtHead(folder, file)
	if err != nil || sum == patch.None {
		return "", false, err
	}
	now, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(file)))
	if err != nil {
		return "", false, err
	}
	unplaced, err := unusedLines(drop, proposal)
	if err != nil {
		return "", false, err
	}
	marked, err := arch.SetDropStatus(held, arch.StatusProcessed, unplaced)
	if err != nil {
		return "", false, nil // the commit holds what is no drop's manifest
	}
	return file, !bytes.Equal(held, now) && bytes.Equal(marked, now), nil
}

// unusedLines are the lines of a drop that nothing of its change set was made
// from, as proposing found them: by the parts that the proposal's report records
// and the drop's text, and never by what the drop's manifest says now. A change
// set that was not made from edits records none.
func unusedLines(drop, proposal *arch.Node) ([]arch.Span, error) {
	var report changeReport
	raw, err := proposal.ChangeReport()
	if err == nil && raw != nil {
		err = json.Unmarshal(raw, &report)
	}
	if err != nil || report.Edits == "" {
		return nil, err
	}
	text, err := drop.Prose()
	if err != nil {
		return nil, err
	}
	return arch.Unplaced(text, report.Items), nil
}

// leftOf says which files of an accepted change are still to be committed, by
// what the change recorded of each file and never by what lies on disk alone. A
// file is done when the last commit holds what the change made of it, and is
// left when the disk holds that. Any other is unknown, as is one that a commit
// had brought to it and that a later one changed. own are the proposal's files,
// its manifest first, which the change does not record: while the last commit
// does not hold the proposal as accepted, each that differs is left.
func leftOf(folder string, own []string, files []patch.File) (left, unknown []string, err error) {
	for _, f := range files {
		file := path.Join(project.GraphDir, f.Path)
		_, head, err := project.AtHead(folder, file)
		if err != nil {
			return nil, nil, err
		}
		if head == f.After {
			continue
		}
		disk := patch.None
		if content, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(file))); err == nil {
			disk = patch.Sum(content)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, err
		}
		movedOn := (head != f.Before || head == patch.None) && project.WasCommitted(folder, file, f.After)
		switch {
		case disk != f.After || movedOn:
			unknown = append(unknown, file)
		default:
			differs, err := project.Differs(folder, file)
			if err != nil {
				return nil, nil, err
			}
			if differs { // else git holds it in a form of its own, as with line ends
				left = append(left, file)
			}
		}
	}
	manifest, _, err := project.AtHead(folder, own[0])
	if err != nil {
		return nil, nil, err
	}
	var last struct {
		Status string `json:"status"`
	}
	accepted := json.Unmarshal(manifest, &last) == nil && last.Status == arch.StatusAccepted
	for _, file := range own {
		differs, err := project.Differs(folder, file)
		if err != nil {
			return nil, nil, err
		}
		_, head, err := project.AtHead(folder, file)
		if err != nil {
			return nil, nil, err
		}
		// Once the proposal is committed as accepted, only what no commit holds is left.
		if differs && (!accepted || head == patch.None) && !slices.Contains(left, file) {
			left = append(left, file)
		}
	}
	return left, unknown, nil
}

// moveRecord moves the record ref of the graph in dir to status. With a hash
// it refuses a record that has another: it, a node it is about or a decision
// that binds its answer is not what the caller read. Accepting a proposal that
// holds a change set applies it (see acceptChange).
func moveRecord(dir, ref, status, by, answer, notes, ifHash string, out, errw io.Writer) int {
	g, problems, err := arch.Load(dir)
	if err != nil {
		return fail(errw, err)
	}
	n, err := g.Resolve(ref)
	// a change that was cut off can leave errors that applying the rest mends
	applies := err == nil && n.HasChange() && n.Manifest.Status == arch.StatusOpen && status == arch.StatusAccepted
	if hasErrors(problems) && !applies {
		refused := &lintErrors{problems: problems}
		for _, p := range problems {
			if p.Severity == diag.Error {
				refused.errors++
			} else {
				refused.warnings++
			}
		}
		refused.report(errw, "no record is changed")
		return ExitProblems
	}
	if err != nil {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	moves, isRecord := recordMoves[n.Kind]
	if !isRecord {
		fmt.Fprintf(errw, "forma: %s is a %s, not a record: only a decision, a proposal, a question or a drop has a status\n", n.Path, n.Kind)
		return ExitProblems
	}
	if ifHash != "" {
		now, err := g.RecordHash(n)
		if err != nil {
			return fail(errw, err)
		}
		if now != ifHash {
			fmt.Fprintf(errw, "forma: %s, a node it is about or a decision that binds it changed since it was read: its hash is %s, not %s\n", n.Path, now, ifHash)
			return ExitProblems
		}
	}
	old := n.Manifest.Status
	if !contains(moves[old], status) {
		fmt.Fprintf(errw, "forma: %s\n", refusedMove(n.Path, n.Kind, old, status, moves))
		return ExitProblems
	}
	successor := ""
	switch {
	case n.Kind == "decision":
		if by == "" {
			fmt.Fprintf(errw, "forma: a superseded decision names the decision that replaces it: give --by <ref> for %s\n", n.Path)
			return ExitProblems
		}
		next, err := g.Resolve(by)
		if err != nil {
			fmt.Fprintf(errw, "forma: --by: %v\n", err)
			return ExitProblems
		}
		if next.Kind != "decision" || next == n {
			what := "a " + next.Kind
			if next == n {
				what = "the decision itself"
			}
			fmt.Fprintf(errw, "forma: --by names another decision, and %s is %s\n", next.Path, what)
			return ExitProblems
		}
		successor = next.ID
	case by != "":
		fmt.Fprintf(errw, "forma: --by is for a decision moved to superseded, and %s is a %s\n", n.Path, n.Kind)
		return ExitProblems
	}

	if answer != "" && !contains(n.Manifest.Options, answer) {
		if n.Kind != "question" {
			fmt.Fprintf(errw, "forma: --answer is for a question moved to answered, and %s is a %s\n", n.Path, n.Kind)
		} else {
			fmt.Fprintf(errw, "forma: %q is not one of the options of %s: %s\n", answer, n.Path, strings.Join(n.Manifest.Options, " | "))
		}
		return ExitProblems
	}

	if notes != "" && (n.Kind != "proposal" || status != arch.StatusRejected) {
		fmt.Fprintf(errw, "forma: --notes is for a proposal moved to rejected, and %s is a %s moved to %s\n", n.Path, n.Kind, status)
		return ExitProblems
	}

	file := n.File()
	src, err := os.ReadFile(file)
	if err != nil {
		return fail(errw, err)
	}
	next, err := arch.SetStatus(src, status, successor, answer, notes)
	if err != nil {
		return fail(errw, fmt.Errorf("%s: %w", file, err))
	}
	if applies {
		return acceptChange(g, n, next, out, errw)
	}
	// The drop a rejected change set was made from is new again, so that another
	// can be made from it. It is written first: a command that was cut off leaves
	// the proposal open, to be rejected again.
	var again *arch.Node
	if n.HasChange() && status == arch.StatusRejected {
		if d := g.ByID(n.Manifest.From); d != nil && d.Kind == arch.DropKind && d.Manifest.Status == arch.StatusProcessed {
			again = d
		}
	}
	var dropWas []byte
	if again != nil {
		if dropWas, err = os.ReadFile(again.File()); err != nil {
			return fail(errw, err)
		}
		dropNow, err := arch.SetDropStatus(dropWas, arch.StatusNew, nil)
		if err != nil {
			return fail(errw, fmt.Errorf("%s: %w", again.File(), err))
		}
		if err := atomicfile.Write(again.File(), dropNow); err != nil {
			return fail(errw, err)
		}
	}
	if err := atomicfile.Write(file, next); err != nil {
		return fail(errw, err)
	}
	// the new file must leave a graph that lints; if it does not, the old
	// file is put back
	if _, after, err := arch.Load(dir); err != nil || hasErrors(after) {
		if werr := atomicfile.Write(file, src); werr != nil {
			return fail(errw, werr)
		}
		if again != nil {
			if werr := atomicfile.Write(again.File(), dropWas); werr != nil {
				return fail(errw, werr)
			}
		}
		if err != nil {
			return fail(errw, err)
		}
		hint := false
		for _, pr := range after {
			if pr.Severity == diag.Error {
				fmt.Fprintln(errw, pr)
				hint = hint || pr.Code == "uncited-supersede"
			}
		}
		if hint {
			fmt.Fprintln(errw, `forma: write "superseded": true on the cites of the decision, then move it`)
		}
		fmt.Fprintf(errw, "forma: the move would leave the graph with errors, so %s is unchanged\n", file)
		return ExitProblems
	}
	fmt.Fprintf(out, "%s: %s -> %s (%s)\n", n.Path, old, status, file)
	if again != nil {
		fmt.Fprintf(out, "%s: processed -> new (%s)\n", again.Path, again.File())
	}
	return ExitOK
}

func hasErrors(problems []diag.Problem) bool {
	for _, p := range problems {
		if p.Severity == diag.Error {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// refusedMove says why a record may not move from its status to another.
func refusedMove(path, kind, old, status string, moves map[string][]string) string {
	if len(moves[old]) == 0 {
		return fmt.Sprintf("%s is a %s with status %q, which no move leaves; the moves of a %s are %s", path, kind, old, kind, listMoves(kind))
	}
	return fmt.Sprintf("a %s moves from %s to %s, not to %q; %s is %s", kind, old, strings.Join(moves[old], " or "), status, path, old)
}

// listMoves lists the moves of a kind, such as "open to answered".
func listMoves(kind string) string {
	var parts []string
	froms := make([]string, 0, len(recordMoves[kind]))
	for from := range recordMoves[kind] {
		froms = append(froms, from)
	}
	sort.Strings(froms)
	for _, from := range froms {
		parts = append(parts, from+" to "+strings.Join(recordMoves[kind][from], " or "))
	}
	return strings.Join(parts, "; ")
}
