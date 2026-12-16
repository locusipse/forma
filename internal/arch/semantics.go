package arch

import (
	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/intent"
)

// semantics checks what only the whole graph can say: the references, the
// citations of superseded decisions, and the mechanical gaps.
func (l *loader) semantics() {
	for _, n := range l.g.Nodes {
		k, ok := kindOf(n.Kind)
		if !ok {
			continue
		}
		file := n.Loc.File
		kn := n.KDL
		kids := kidsOf(n.Kind) // lines the node may not hold are already reported
		if contains(kids, "requires") {
			for _, req := range children(kn, "requires") {
				l.requires(file, req)
			}
		}
		for _, name := range []string{"about", "supersedes", "superseded-by"} {
			if !contains(kids, name) {
				continue
			}
			for _, ch := range children(kn, name) {
				for _, e := range ch.Entries {
					if e.IsProp || e.CommentedOut {
						continue
					}
					target := l.ref(file, e)
					if _, known := kindOf(targetKind(target)); known && name != "about" && target.Kind != "decision" {
						l.err(at(file, e.Pos), "wrong-kind", "%s names a decision; %q is a %s", name, target.Path, target.Kind)
					}
				}
			}
		}
		if contains(kids, "cites") {
			for _, ch := range children(kn, "cites") {
				l.cites(file, ch)
			}
		}
		l.gaps(n, k)
	}
}

// ref resolves the reference written in the argument e, reporting it when
// it names no node or more than one.
func (l *loader) ref(file string, e *kdl.Entry) *Node {
	if e.Value.Kind != kdl.String {
		return nil // reported as a bad value
	}
	n, err := l.g.Resolve(e.Value.Str())
	if err != nil {
		l.err(at(file, e.Pos), "unknown-reference", "%v", err)
		return nil
	}
	return n
}

func firstArgEntry(n *kdl.Node) *kdl.Entry {
	for _, e := range n.Entries {
		if !e.IsProp && !e.CommentedOut {
			return e
		}
	}
	return nil
}

func (l *loader) requires(file string, req *kdl.Node) {
	e := firstArgEntry(req)
	if e == nil {
		return
	}
	target := l.ref(file, e)
	uses := children(req, "uses")
	if len(uses) == 0 {
		l.add(at(file, req.Pos), intent.Warning, "no-contract", "requires %q names nothing it uses", e.Value.Str())
	}
	if target == nil {
		return
	}
	if k, ok := kindOf(target.Kind); ok && k.Family != FamilyArchitecture {
		l.err(at(file, e.Pos), "wrong-kind", "requires names an architecture or outside node; %q is a %s", target.Path, target.Kind)
		return
	}
	exposed := map[string]bool{}
	for _, ex := range children(target.KDL, "exposes") {
		for _, v := range ex.Args() {
			exposed[v.Str()] = true
		}
	}
	for _, u := range uses {
		ue := firstArgEntry(u)
		if ue == nil || ue.Value.Kind != kdl.String {
			continue
		}
		if !exposed[ue.Value.Str()] {
			l.add(at(file, ue.Pos), intent.Warning, "unexposed", "%q does not expose %q", target.Path, ue.Value.Str())
		}
	}
}

// cites checks a citation: citing a superseded decision must say so.
func (l *loader) cites(file string, ch *kdl.Node) {
	e := firstArgEntry(ch)
	if e == nil {
		return
	}
	target := l.ref(file, e)
	if target == nil || target.Kind != "decision" {
		return
	}
	if prop(target.KDL, "status") != "superseded" {
		return
	}
	if v, ok := ch.Prop("superseded"); !ok || !v.Bool() {
		l.err(at(file, e.Pos), "uncited-supersede",
			"%q is superseded; write cites with superseded=#true to cite it", target.Path)
	}
}

// gaps reports the mechanical gaps of a node without failing the graph.
func (l *loader) gaps(n *Node, k kindInfo) {
	if k.Family == FamilyRecord || n.Kind == "outside" {
		return
	}
	evals := len(children(n.KDL, "accept")) > 0 || len(children(n.KDL, "invariant")) > 0
	for _, ex := range children(n.KDL, "exposes") {
		if len(children(ex, "budget")) > 0 || len(children(ex, "promise")) > 0 {
			evals = true
		}
	}
	if !evals {
		l.add(n.Loc, intent.Warning, "no-evals", "%q has no accept, invariant, budget or promise", n.Path)
	}
	if k.Family == FamilyArchitecture && n.Kind != "system" && len(children(n.KDL, "pattern")) == 0 {
		l.add(n.Loc, intent.Warning, "no-pattern", "%q follows no pattern", n.Path)
	}
}

// targetKind is the kind of a resolved node, or "" when there is none.
func targetKind(n *Node) string {
	if n == nil {
		return ""
	}
	return n.Kind
}
