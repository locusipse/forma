package project

// The links of a change of the design: added, removed or moved in a copy of a
// project's graph, checked as the link commands check them.

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
)

// What is done to a link.
const (
	LinkAdd    = "add"
	LinkRemove = "remove"
	LinkMove   = "move"
)

// A LinkOp is one link to add, remove or move. Node holds the link, Project
// and Item are the other project's, by ID or name. At is the commit of that
// project that the caller saw, and Pin is for a link that is added.
type LinkOp struct {
	Do      string `json:"do"`
	Node    string `json:"node"`
	Project string `json:"project,omitempty"`
	Item    string `json:"item"`
	Pin     bool   `json:"pin,omitempty"`
	At      string `json:"at,omitempty"`
}

// A LinkDone is what a LinkOp did.
type LinkDone struct {
	Do           string   `json:"do"`
	Node         string   `json:"node"`
	NodeName     string   `json:"node_name"`
	OtherProject string   `json:"other_project"`
	OtherName    string   `json:"other_project_name"`
	Item         string   `json:"item"`
	ItemNames    []string `json:"item_names"`
	Follow       string   `json:"follow"`
	Commit       string   `json:"commit,omitempty"` // of the other project, as the link now records it
	Had          bool     `json:"had,omitempty"`    // the link to add was there, and stays as it is
}

// ErrLink refuses a LinkOp that cannot be done, and ErrOtherMoved one whose
// other project is not at the commit the caller saw.
var (
	ErrLink       = errors.New("the link cannot be changed")
	ErrOtherMoved = errors.New("the other project changed")
)

// ChangeLink does op in g, a copy of the graph of p. It writes the node's
// manifest there and nothing else.
func (h Home) ChangeLink(p Project, g *arch.Graph, op LinkOp) (LinkDone, error) {
	done := LinkDone{Do: op.Do, ItemNames: []string{}}
	refuse := func(format string, args ...any) (LinkDone, error) {
		return done, fmt.Errorf("%w: "+format, append([]any{ErrLink}, args...)...)
	}
	seen := func(commit, name string) error {
		if op.At == "" || commit == op.At || len(op.At) >= 12 && strings.HasPrefix(commit, op.At) {
			return nil
		}
		return fmt.Errorf("%w: project %s is not at commit %s any more", ErrOtherMoved, name, op.At)
	}
	write := func(n *arch.Node, edit func([]byte) ([]byte, error)) error {
		raw, err := os.ReadFile(n.File())
		if err != nil {
			return err
		}
		next, err := edit(raw)
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrLink, n.Path, err)
		}
		return atomicfile.Write(n.File(), next)
	}
	switch op.Do {
	case LinkAdd:
		add, err := h.newLink(p, g, op.Node, op.Project, op.Item, op.Pin)
		if err != nil {
			return refuse("%v", err)
		}
		done.Node, done.NodeName = add.node.ID, add.node.Path
		done.OtherProject, done.OtherName = add.target.ID, add.target.Name
		done.Item, done.ItemNames, done.Follow, done.Had = add.item.ID, add.item.Names, add.req.Follow, add.had
		if add.had {
			return done, nil
		}
		done.Commit = add.req.Checked.Commit
		if err := seen(done.Commit, add.target.Name); err != nil {
			return done, err
		}
		return done, write(add.node, func(raw []byte) ([]byte, error) { return arch.AddLink(raw, add.req) })
	case LinkRemove, LinkMove:
	default:
		return refuse("do is %s, %s or %s, not %q", LinkAdd, LinkRemove, LinkMove, op.Do)
	}
	n, err := g.Resolve(op.Node)
	if err != nil {
		return refuse("%v", err)
	}
	read := h.sources()
	var found []LinkStatus
	for _, req := range n.Manifest.Requires {
		if !req.IsLink() {
			continue
		}
		l := read.status(n, req)
		if (l.Item == op.Item || slices.Contains(l.ItemNames, op.Item)) &&
			(op.Project == "" || l.OtherProject == op.Project || l.OtherName == op.Project) {
			found = append(found, l)
		}
	}
	switch {
	case len(found) == 0:
		return refuse("%s has no link to an item with the ID or name %q", n.Path, op.Item)
	case len(found) > 1:
		return refuse("%s has %d links that fit %q: give the item's ID and the project", n.Path, len(found), op.Item)
	}
	l := found[0]
	done.Node, done.NodeName = n.ID, n.Path
	done.OtherProject, done.OtherName = l.OtherProject, l.OtherName
	done.Item, done.Follow = l.Item, l.Follow
	if l.ItemNames != nil {
		done.ItemNames = l.ItemNames
	}
	if op.Do == LinkRemove {
		return done, write(n, func(raw []byte) ([]byte, error) { return arch.RemoveLink(raw, l.OtherProject, l.Item) })
	}
	from := read.get(l.OtherProject)
	switch {
	case from.err != nil:
		return refuse("it is unresolved: %v", from.err)
	case l.State == LinkBroken:
		return refuse("it is broken: %s", l.Problem)
	}
	latest := from.latest()
	done.Commit = latest.Commit
	if err := seen(latest.Commit, l.OtherName); err != nil {
		return done, err
	}
	if l.Checked == latest {
		done.Had = true
		return done, nil
	}
	return done, write(n, func(raw []byte) ([]byte, error) { return arch.SetChecked(raw, l.OtherProject, l.Item, latest) })
}

// TellLinks tells Planar, when there is one, what a project now requires.
func (h Home) TellLinks(p Project) { h.tellLinks(p) }
