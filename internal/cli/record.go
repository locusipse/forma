package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/diag"
)

// recordMoves are the moves of a record's status that the program makes, by
// kind and from the status the record has. Any other move is refused.
var recordMoves = map[string]map[string][]string{
	"question": {"open": {"answered"}},
	"proposal": {"open": {"accepted", "rejected"}},
	"decision": {"accepted": {"superseded"}},
}

// runRecord moves a record to another status by rewriting the status in its
// file and nothing else the file holds. It does not commit.
func runRecord(args []string, out, errw io.Writer) int {
	fs := newFlags("record", "[dir] <ref> <status>", errw)
	by := fs.String("by", "", "for a decision moved to superseded: the decision that replaces it, which the file then names in a superseded-by line")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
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
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	g, _, code, ok := p.loadRefusing("no record is changed", errw)
	if !ok {
		return code
	}
	n, err := g.Resolve(ref)
	if err != nil {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	moves, isRecord := recordMoves[n.Kind]
	if !isRecord {
		fmt.Fprintf(errw, "forma: %s is a %s, not a record: only a decision, a proposal or a question has a status\n", n.Path, n.Kind)
		return ExitProblems
	}
	old := ""
	if v, ok := n.KDL.Prop("status"); ok {
		old = v.Str()
	}
	if !contains(moves[old], status) {
		fmt.Fprintf(errw, "forma: %s\n", refusedMove(n, old, status, moves))
		return ExitProblems
	}
	var successor *arch.Node
	switch {
	case n.Kind == "decision":
		if *by == "" {
			fmt.Fprintf(errw, "forma: a superseded decision names the decision that replaces it: give --by <ref> for %s\n", n.Path)
			return ExitProblems
		}
		if successor, err = g.Resolve(*by); err != nil {
			fmt.Fprintf(errw, "forma: --by: %v\n", err)
			return ExitProblems
		}
		if successor.Kind != "decision" || successor == n {
			fmt.Fprintf(errw, "forma: --by names another decision, and %s is %s\n", successor.Path, aKind(successor, n))
			return ExitProblems
		}
	case *by != "":
		fmt.Fprintf(errw, "forma: --by is for a decision moved to superseded, and %s is a %s\n", n.Path, n.Kind)
		return ExitProblems
	}

	file := n.Loc.File
	src, err := os.ReadFile(file)
	if err != nil {
		return fail(errw, err)
	}
	next, err := moveRecord(src, n, status, successor)
	if err != nil {
		return fail(errw, fmt.Errorf("%s: %w", file, err))
	}
	if err := atomicfile.Write(file, next); err != nil {
		return fail(errw, err)
	}
	// the new file must leave a graph that lints; if it does not, the old
	// file is put back
	if _, problems, err := arch.Load(p.dir); err != nil || hasErrors(problems) {
		if werr := atomicfile.Write(file, src); werr != nil {
			return fail(errw, werr)
		}
		if err != nil {
			return fail(errw, err)
		}
		hint := false
		for _, pr := range problems {
			if pr.Severity == diag.Error {
				fmt.Fprintln(errw, pr)
				hint = hint || pr.Code == "uncited-supersede"
			}
		}
		if hint {
			fmt.Fprintln(errw, "forma: write superseded=#true on the cites lines of the decision, then move it")
		}
		fmt.Fprintf(errw, "forma: the move would leave the graph with errors, so %s is unchanged\n", file)
		return ExitProblems
	}
	fmt.Fprintf(out, "%s: %s -> %s (%s)\n", n.Path, old, status, file)
	return ExitOK
}

func aKind(n, self *arch.Node) string {
	if n == self {
		return "the decision itself"
	}
	return "a " + n.Kind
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
func refusedMove(n *arch.Node, old, status string, moves map[string][]string) string {
	if len(moves[old]) == 0 {
		return fmt.Sprintf("%s is a %s with status %q, which no move leaves; the moves of a %s are %s", n.Path, n.Kind, old, n.Kind, listMoves(n.Kind))
	}
	return fmt.Sprintf("a %s moves from %s to %s, not to %q; %s is %s", n.Kind, old, strings.Join(moves[old], " or "), status, n.Path, old)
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

// moveRecord returns the file with the status of the node n set to status.
// Every other byte of the file is the same. A decision gains a superseded-by
// line naming successor, after its last about line.
func moveRecord(src []byte, n *arch.Node, status string, successor *arch.Node) ([]byte, error) {
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		return nil, err
	}
	doc.QuoteStrings = true
	k := findAt(doc.Nodes, n.KDL.Pos)
	if k == nil {
		return nil, fmt.Errorf("the node %s is not at %s any more", n.Path, n.KDL.Pos)
	}
	k.SetProp("status", kdl.NewString(status))
	if successor != nil {
		line := kdl.NewNode("superseded-by")
		line.AddArg(kdl.NewString(successor.Path))
		at := len(k.Children.Nodes)
		for i, ch := range k.Children.Nodes {
			if ch.Name == "about" && !ch.CommentedOut {
				at = i + 1
			}
		}
		nodes := k.Children.Nodes
		nodes = append(nodes[:at:at], append([]*kdl.Node{line}, nodes[at:]...)...)
		k.Children.Nodes = nodes
	}
	next := doc.Bytes()
	if bytes.Equal(next, src) {
		return nil, fmt.Errorf("the file would not change")
	}
	return next, nil
}

// findAt finds the active node that starts at pos, at any depth.
func findAt(nodes []*kdl.Node, pos kdl.Position) *kdl.Node {
	for _, n := range nodes {
		if n.CommentedOut {
			continue
		}
		if n.Pos == pos {
			return n
		}
		if f := findAt(n.ChildNodes(), pos); f != nil {
			return f
		}
	}
	return nil
}
