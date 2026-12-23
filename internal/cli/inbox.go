package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/patch"
)

// The inbox a page shows, and the change sets a person judges in it. A page
// writes here what forma drop and forma record write, by the same code.

const (
	inboxFormat   = "inbox"
	changeFormat  = "change-view"
	inboxVersion  = 1
	maxDropBody   = 4 << 20 // bytes of a POST /api/inbox body
	maxChangeBody = 1 << 20 // bytes of a POST /api/change body
)

// An inboxView is what GET /api/inbox answers.
type inboxView struct {
	Forma   string        `json:"forma"`
	Version int           `json:"version"`
	Drops   []inboxDrop   `json:"drops"`   // in the order they were dropped
	Changes []inboxChange `json:"changes"` // the proposals that hold a change, likewise
}

type inboxDrop struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Status   string      `json:"status"`
	Unplaced []arch.Span `json:"unplaced"`
}

type inboxChange struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Undo   string `json:"undo,omitempty"`
	From   string `json:"from,omitempty"` // the drop it was made from
}

// A changeView is what GET /api/change answers: one change set as a person
// judges it. Hash names what was read, and the answer to it must repeat it.
type changeView struct {
	Forma   string          `json:"forma"`
	Version int             `json:"version"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Status  string          `json:"status"`
	Hash    string          `json:"hash"`
	Text    string          `json:"text"`
	Undo    string          `json:"undo,omitempty"`
	Notes   string          `json:"notes,omitempty"`
	Drop    *dropText       `json:"drop,omitempty"`
	Report  json.RawMessage `json:"report,omitempty"`
	// Applies says whether an open change can be accepted as the graph is now,
	// and Why what stops it.
	Applies bool   `json:"applies"`
	Why     string `json:"why,omitempty"`
	// Files is each file the change touches before and after, when it applies.
	Files []changedFile `json:"files"`
	Diff  string        `json:"diff"`
}

// A dropText is a drop with its text cut into the lines that the parts of a
// change set name, from 1.
type dropText struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Status   string      `json:"status"`
	Lines    []string    `json:"lines"`
	Unplaced []arch.Span `json:"unplaced"`
}

// A changedFile is one file of a node. Before is absent from a file that is
// added, After from one that is removed.
type changedFile struct {
	Path   string  `json:"path"`
	Node   string  `json:"node"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Before *string `json:"before,omitempty"`
	After  *string `json:"after,omitempty"`
}

func spans(s []arch.Span) []arch.Span {
	if s == nil {
		return []arch.Span{}
	}
	return s
}

func (s *server) apiInbox(w http.ResponseWriter, r *http.Request) {
	if !allow(w, r, http.MethodGet, http.MethodPost) {
		return
	}
	if r.Method == http.MethodPost && !s.writable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The inbox works on a graph with lint errors, as forma drop does.
	g, _, err := arch.Load(s.p.dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.Method == http.MethodPost {
		s.postDrop(w, r, g)
		return
	}
	view := inboxView{Forma: inboxFormat, Version: inboxVersion, Drops: []inboxDrop{}, Changes: []inboxChange{}}
	for _, n := range g.Nodes {
		switch {
		case n.Kind == arch.DropKind:
			view.Drops = append(view.Drops, inboxDrop{n.ID, n.Name, n.Manifest.Status, spans(n.Manifest.Unplaced)})
		case n.HasChange():
			view.Changes = append(view.Changes, inboxChange{n.ID, n.Name, n.Manifest.Status, n.Manifest.Undo, n.Manifest.From})
		}
	}
	// an ID starts with the time it was made
	slices.SortStableFunc(view.Drops, func(a, b inboxDrop) int { return strings.Compare(a.ID, b.ID) })
	slices.SortStableFunc(view.Changes, func(a, b inboxChange) int { return strings.Compare(a.ID, b.ID) })
	respondJSON(w, http.StatusOK, view)
}

// postDrop puts the text of a request in the inbox: {"text": ..., "name": ...,
// "file": ...}, the last two optional.
func (s *server) postDrop(w http.ResponseWriter, r *http.Request, g *arch.Graph) {
	var body struct {
		Text string `json:"text"`
		Name string `json:"name"`
		File string `json:"file"`
	}
	if !readBody(w, r, maxDropBody, "a drop", `{"text": <text>, "name": <name>, "file": <file name>}`, &body) {
		return
	}
	id, name, err := g.AddDrop(body.Name, body.File, []byte(body.Text))
	switch {
	case errors.Is(err, arch.ErrDrop):
		respondError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		respondJSON(w, http.StatusCreated, inboxDrop{id, name, arch.StatusNew, []arch.Span{}})
	}
}

// apiChange shows one change set, or answers it: accepted applies all of it,
// rejected sends it back with notes and applies none of it.
func (s *server) apiChange(w http.ResponseWriter, r *http.Request) {
	if !allow(w, r, http.MethodGet, http.MethodPost) {
		return
	}
	var body struct {
		Ref    string `json:"ref"`
		Status string `json:"status"`
		Hash   string `json:"hash"`
		Notes  string `json:"notes"`
	}
	write := r.Method == http.MethodPost
	if write {
		if !s.writable(w, r) || !readBody(w, r, maxChangeBody, "an answer",
			`{"ref": <ref>, "status": "accepted" or "rejected", "hash": <hash>, "notes": <notes>}`, &body) {
			return
		}
		switch {
		case body.Status != arch.StatusAccepted && body.Status != arch.StatusRejected:
			respondError(w, http.StatusBadRequest, fmt.Sprintf("a change set is accepted or rejected, not %q", body.Status))
			return
		case body.Hash == "":
			respondError(w, http.StatusBadRequest, "the answer names the change set that was read: give its hash")
			return
		case body.Status == arch.StatusAccepted && strings.TrimSpace(body.Notes) != "":
			respondError(w, http.StatusBadRequest, "a change set is accepted as it is: notes go with one that is sent back")
			return
		}
	} else {
		params := r.URL.Query()
		if len(params) != 1 || len(params["ref"]) != 1 {
			respondError(w, http.StatusBadRequest, "the change set is given as one ref")
			return
		}
		body.Ref = params.Get("ref")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g, _, err := arch.Load(s.p.dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	n, err := g.Resolve(body.Ref)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !n.HasChange() {
		respondError(w, http.StatusBadRequest, fmt.Sprintf("%s holds no change set", n.Path))
		return
	}
	hash, err := g.RecordHash(n)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !write {
		view, err := changeOf(g, n, hash)
		if err != nil {
			s.fail(w, err)
			return
		}
		respondJSON(w, http.StatusOK, view)
		return
	}
	if body.Hash != hash {
		respondError(w, http.StatusPreconditionFailed, fmt.Sprintf("%s changed since it was read: read it again before you answer", n.Path))
		return
	}
	var out, errw bytes.Buffer
	switch moveRecord(s.p.dir, n.ID, body.Status, "", "", strings.TrimSpace(body.Notes), hash, &out, &errw) {
	case ExitOK:
		respondJSON(w, http.StatusOK, struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Said   string `json:"said"`
		}{n.ID, body.Status, out.String()})
	case ExitProblems:
		respondError(w, http.StatusUnprocessableEntity, strings.TrimPrefix(strings.TrimSpace(errw.String()), "forma: "))
	default:
		s.fail(w, errors.New(strings.TrimPrefix(strings.TrimSpace(errw.String()), "forma: ")))
	}
}

func changeOf(g *arch.Graph, n *arch.Node, hash string) (changeView, error) {
	v := changeView{
		Forma: changeFormat, Version: inboxVersion, ID: n.ID, Name: n.Name, Status: n.Manifest.Status, Hash: hash,
		Undo: n.Manifest.Undo, Notes: n.Manifest.Notes, Files: []changedFile{},
	}
	var err error
	if v.Text, err = n.Prose(); err != nil {
		return v, err
	}
	if v.Report, err = n.ChangeReport(); err != nil {
		return v, err
	}
	diff, err := n.ChangeBytes()
	if err != nil {
		return v, err
	}
	v.Diff = string(diff)
	if d := g.ByID(n.Manifest.From); d != nil && d.Kind == arch.DropKind {
		text, err := d.Prose()
		if err != nil {
			return v, err
		}
		v.Drop = &dropText{d.ID, d.Name, d.Manifest.Status, arch.DropLines(text), spans(d.Manifest.Unplaced)}
	}
	if v.Status != arch.StatusOpen {
		return v, nil
	}
	files, err := n.Change()
	if err != nil {
		return v, err
	}
	tried, err := tryChange(g.Dir, files)
	if err != nil {
		return v, err
	}
	defer tried.remove()
	if v.Applies, v.Why = tried.why == "", tried.why; !v.Applies {
		return v, nil
	}
	after, _, err := arch.Load(tried.dir())
	if err != nil {
		return v, err
	}
	v.Files, err = changedFiles(g, after, files)
	return v, err
}

// changedFiles reads each file of a change in the graph before it and after it.
func changedFiles(before, after *arch.Graph, files []patch.File) ([]changedFile, error) {
	out := []changedFile{}
	for _, f := range files {
		c := changedFile{Path: f.Path, Node: strings.Split(f.Path, "/")[0]}
		if n := after.ByID(c.Node); n != nil {
			c.Name, c.Kind = n.Path, n.Kind
		} else if n := before.ByID(c.Node); n != nil {
			c.Name, c.Kind = n.Path, n.Kind
		}
		var err error
		if c.Before, err = textAt(before.Dir, f.Path); err != nil {
			return nil, err
		}
		if c.After, err = textAt(after.Dir, f.Path); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// textAt reads a file of a graph, or gives nil when there is none.
func textAt(dir, file string) (*string, error) {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	text := string(b)
	return &text, nil
}

// readBody reads the one JSON value of a request that writes into v, and answers
// 413 or 400 when it cannot. Bytes that are not UTF-8 are refused, since reading
// them as JSON would change them.
func readBody(w http.ResponseWriter, r *http.Request, limit int64, what, shape string, v any) bool {
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(http.MaxBytesReader(w, r.Body, limit)); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			respondError(w, http.StatusRequestEntityTooLarge, "the body is larger than "+what+" may be")
			return false
		}
		respondError(w, http.StatusBadRequest, "the body cannot be read: "+err.Error())
		return false
	}
	if !utf8.Valid(raw.Bytes()) {
		respondError(w, http.StatusBadRequest, "the body is not UTF-8")
		return false
	}
	dec := json.NewDecoder(&raw)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		respondError(w, http.StatusBadRequest, "the body is not "+shape+": "+err.Error())
		return false
	}
	if dec.More() {
		respondError(w, http.StatusBadRequest, "the body is more than one JSON value")
		return false
	}
	return true
}
