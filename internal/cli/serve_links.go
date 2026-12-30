package cli

// What a server of a project folder says of its links, and the read-only
// routes to the graphs of the other projects of Forma's home.

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
)

const (
	projectsRoute = "/api/projects/"
	linkedFolder  = "linked" // in .forma: the views of other projects
)

// A viewProject names a linked project.
type viewProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// A viewLink is one link of a node. The name of the other project, the item's
// names and its node are left out when this machine does not know them.
type viewLink struct {
	OtherProject string `json:"other_project"`
	Item         string `json:"item"`
	Follow       string `json:"follow"`
	State        string `json:"state"`
	// null when the versions after the checked commit cannot be counted.
	VersionsBehind *int     `json:"versions_behind"`
	OtherName      string   `json:"other_project_name,omitempty"`
	ItemNames      []string `json:"item_names,omitempty"`
	ItemNode       string   `json:"item_node,omitempty"`
	Problem        string   `json:"problem,omitempty"`
}

// formaHome is Forma's home for the server, which only reads: Planar, when
// there is one, is asked once where the project folders are. The caller holds
// s.mu.
func (s *server) formaHome() (project.Home, error) {
	if s.home == nil {
		h, err := project.DefaultHome()
		if err != nil {
			return h, err
		}
		h = h.ReadingPlanar(s.logw)
		h.Sync()
		s.home = &h
	}
	return *s.home, nil
}

// addLinks puts the links on the nodes of a graph of a project folder. The
// other projects are read on every request, so a link can change while the
// hash of this graph does not.
func (s *server) addLinks(view *graphView) error {
	if !project.IsFolder(s.p.root) {
		return nil
	}
	if err := settled(s.p.root, s.logw); err != nil {
		return err
	}
	g, _, err := arch.Load(s.p.dir)
	if err != nil {
		return err
	}
	h, err := s.formaHome()
	if err != nil {
		return err
	}
	byNode := map[string][]viewLink{}
	for _, l := range h.GraphLinks(g, &s.links) {
		v := viewLink{OtherProject: l.OtherProject, Item: l.Item, Follow: l.Follow, State: l.State,
			VersionsBehind: l.VersionsBehind, OtherName: l.OtherName, Problem: l.Problem}
		if l.ItemNode != "" {
			v.ItemNames, v.ItemNode = l.ItemNames, l.ItemNode
		}
		byNode[l.Node] = append(byNode[l.Node], v)
	}
	for i := range view.Nodes {
		view.Nodes[i].Links = byNode[view.Nodes[i].ID]
	}
	return nil
}

// apiProject answers <ID>/graph, <ID>/query/<name> and <ID>/notes for a
// project of the home, as the routes of the served graph do. Only GET is
// taken, and nothing that git shows is written in the other project's folder:
// its view is kept in the .forma folder of the served project.
func (s *server) apiProject(w http.ResponseWriter, r *http.Request, rest string) {
	id, route, _ := strings.Cut(rest, "/")
	query, isQuery := strings.CutPrefix(route, "query/")
	if !arch.IsProjectID(id) || route != "graph" && route != "notes" && !isQuery {
		respondError(w, http.StatusNotFound, "no such route; the routes of another project are /api/projects/<project ID>/graph, /query/<name> and /notes")
		return
	}
	if !allow(w, r, http.MethodGet) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	other, status, err := s.other(id)
	if err != nil {
		if status == http.StatusInternalServerError {
			s.fail(w, err)
		} else {
			respondError(w, status, err.Error())
		}
		return
	}
	switch {
	case route == "graph":
		other.apiGraph(w, r)
	case isQuery:
		other.apiQuery(w, r, query)
	default:
		other.otherNotes(w, r)
	}
}

// other is the server of another project, found by its ID. The caller holds
// s.mu.
func (s *server) other(id string) (*server, int, error) {
	h, err := s.formaHome()
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	found, err := h.Provider(id)
	if errors.Is(err, project.ErrUnknownProject) {
		return nil, http.StatusNotFound, err
	}
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	p := found.Project
	dir := filepath.Join(p.Dir, project.GraphDir)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, http.StatusNotFound, fmt.Errorf("project %s has no graph folder", p.Name)
	}
	other := s.others[id]
	built := other != nil && other.p.dir == dir
	if !built {
		views := filepath.Join(s.p.root, store.Folder, linkedFolder, id)
		other = &server{p: graphProject{root: p.Dir, dir: dir, views: views}, logw: s.logw}
		if s.others == nil {
			s.others = map[string]*server{}
		}
		s.others[id] = other
	}
	other.as = &viewProject{p.ID, p.Name}
	// forma results rebuilds the project's own view, not this one.
	data, err := os.ReadFile(other.p.resultsPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, http.StatusInternalServerError, err
	}
	if results := fmt.Sprintf("%x", sha256.Sum256(data)); !built || results != other.results {
		if err := os.Remove(other.p.viewPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, http.StatusInternalServerError, err
		}
		other.snap, other.results = nil, results
	}
	return other, http.StatusOK, nil
}

// otherNotes lists the notes of another project as they are stored: they are
// not checked against its graph, which would write to them.
func (s *server) otherNotes(w http.ResponseWriter, r *http.Request) {
	if err := settled(s.p.root, s.logw); err != nil {
		s.refuse(w, err)
		return
	}
	g, _, err := arch.Load(s.p.dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	for key := range r.URL.Query() {
		if key != "node" {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("%q is not a parameter of the notes; the node is given as node", key))
			return
		}
	}
	all, err := readNotes(s.p, g, true, io.Discard)
	if err != nil {
		s.fail(w, err)
		return
	}
	shown, err := notesOf(g, all, r.URL.Query().Get("node"))
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if shown == nil {
		shown = []store.Note{}
	}
	respondJSON(w, http.StatusOK, shown)
}
