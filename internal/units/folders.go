package units

import (
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/store"
)

// NewFolders reads the units of a graph of node folders from its snapshot
// (store.DeriveFolders). The graph must have no lint errors. A parked node is
// left out: a parked component is no unit and so is not in the plan, a parked
// feature lands on no unit, and no unit waits on a parked component. The
// parked node stays among the graph and the rows, so it is still named and
// still answers a query. The spec of a unit carries the prose of the
// decisions that bind it, which the snapshot holds as the text of each
// record.
//
// It fails as New does, for a unit whose name cannot be a file name and for
// two units whose names are equal ignoring case.
func NewFolders(g *arch.FolderGraph, snap store.Snapshot) (*Set, error) {
	s := newSet()
	s.folder = g
	return s.read(snap)
}

// folderRecords finds the decisions that bind a unit of node folders and the
// open questions and proposals about it, each with its prose.
func (s *Set) folderRecords(u *Unit) (bound, open []recordText) {
	b, o := s.folder.RecordsAbout(s.folder.ByID(u.Row.ID))
	for _, n := range b {
		bound = append(bound, s.folderRecord(n, "Decision"))
	}
	for _, n := range o {
		open = append(open, s.folderRecord(n, strings.ToUpper(n.Kind[:1])+n.Kind[1:]))
	}
	return bound, open
}

func (s *Set) folderRecord(n *arch.FolderNode, label string) recordText {
	m := n.Manifest
	t := recordText{Label: label, Name: n.Path, Short: arch.Short(n.ID), Undo: m.Undo, Intent: m.Intent,
		Options: m.Options, Text: s.rows[n.ID].Text}
	if m.Recommend != "" {
		t.Recommend = []string{m.Recommend}
	}
	for _, id := range m.About {
		if a := s.folder.ByID(id); a != nil {
			t.About = append(t.About, a.Path)
		}
	}
	return t
}
