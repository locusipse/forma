package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
)

// The address forma serve listens on, and the port it uses unless told another.
const (
	serveHost        = "127.0.0.1"
	servePort        = 7457
	maxNoteBody      = 1 << 20 // bytes of a POST /api/notes body
	graphViewFormat  = "graph-view"
	graphViewVersion = 1

	// The levels of the graph the viewer shows; the fourth, the spec of a
	// component, is written by the program and is not a node.
	levelAtlas     = 1
	levelSystem    = 2
	levelComponent = 3
)

// runServe serves the graph of a project to a page on this machine: the
// page itself, if a folder is given, and a JSON API over the view and the
// notes.
func runServe(args []string, out, errw io.Writer) int {
	fs := newFlags("serve", "[dir]", errw)
	host := fs.String("host", serveHost, "the address to listen on; only "+serveHost+" is accepted")
	port := fs.Int("port", servePort, "the port to listen on; 0 lets the system pick one")
	idle := fs.Duration("idle-exit", 5*time.Minute, "stop after this much inactivity (0 disables automatic shutdown)")
	page := fs.String("page", "", "override the packaged Explorer with a built page folder")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		fs.Usage()
		return ExitUsage
	}
	if *idle < 0 {
		return fail(errw, errors.New("--idle-exit cannot be negative"))
	}
	if *host != serveHost {
		return fail(errw, fmt.Errorf("serve listens on %s only, not %q", serveHost, *host))
	}
	if *port < 0 || *port > 65535 {
		return fail(errw, fmt.Errorf("--port %d is not a port (0 to 65535)", *port))
	}
	root := "."
	if len(pos) == 1 {
		root = pos[0]
	}
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	srv, err := newServer(p, *page, errw)
	if err != nil {
		return fail(errw, err)
	}
	if *page == "" {
		srv.viewer = packagedExplorer
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(serveHost, strconv.Itoa(*port)))
	if err != nil {
		return fail(errw, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serveOn(ctx, ln, srv, out, errw, *idle)
}

// serveOn answers requests on a listener until idle or ctx is done, then lets the
// requests in flight finish.
func serveOn(ctx context.Context, ln net.Listener, h http.Handler, out, errw io.Writer, idle time.Duration) int {
	var mu sync.Mutex
	active := make(map[net.Conn]bool)
	due := time.Now().Add(idle)
	stop := make(chan net.Conn, 1)
	if path := os.Getenv("CTRN_CONTROL"); path != "" {
		control, err := net.Listen("unix", path)
		if err != nil {
			_ = ln.Close()
			return fail(errw, err)
		}
		defer control.Close()
		go serveControl(control, func() int64 {
			mu.Lock()
			defer mu.Unlock()
			if idle == 0 {
				return -2
			}
			if len(active) > 0 {
				return -1
			}
			return max(0, time.Until(due).Milliseconds())
		}, stop)
	}
	fmt.Fprintf(out, "forma: serving at http://%s/ (Ctrl-C stops it)\n", ln.Addr())
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	// Count active connections through the final response flush, including
	// requests queued behind another graph operation. Keep-alive sockets
	// between requests must not extend the lifetime of the server.
	var expired <-chan time.Time
	if idle > 0 {
		timer := time.NewTimer(idle)
		defer timer.Stop()
		expired = timer.C
		hs.ConnState = func(c net.Conn, state http.ConnState) {
			mu.Lock()
			defer mu.Unlock()
			if state == http.StateActive {
				timer.Stop()
				active[c] = true
			} else if active[c] {
				delete(active, c)
				if len(active) == 0 {
					due = time.Now().Add(idle)
					timer.Reset(idle)
				}
			}
		}
	}
	done := make(chan error, 1)
	go func() { done <- hs.Serve(ln) }()
	var ack net.Conn
	select {
	case err := <-done:
		return fail(errw, err)
	case <-ctx.Done():
	case ack = <-stop:
		defer ack.Close()
	case <-expired:
		fmt.Fprintln(out, "forma: stopping after inactivity")
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		return fail(errw, err)
	}
	if ack != nil {
		_ = ack.SetWriteDeadline(time.Now().Add(time.Second))
		replyControl(ack, time.Now(), 0)
	}
	return ExitOK
}

// Packaged builds supply the viewer. A plain Go build remains API-only.
var packagedExplorer fs.FS

// A server answers the requests of a page about one project's graph. The
// handlers run one at a time: a request may rebuild the view, and the view
// is one file.
type server struct {
	viewer   fs.FS
	p        graphProject
	pageRoot string // the page folder with its links resolved, or ""
	logw     io.Writer

	mu   sync.Mutex
	snap *store.Snapshot // the rows of the graph as of snap.Hash

	links  project.StateCache // what linked projects expose
	others map[string]*server // the servers of other projects, by ID
	home   *project.Home      // set by formaHome
	// as names the project of a server of others; results is the hash of the
	// results file its view was built with.
	as      *viewProject
	results string

	// betweenReads, when set, runs after the view is made current and before
	// a query reads it. Tests use it to change the files in that window.
	betweenReads func()
}

// newServer makes the handler of a project. page is the folder of a built
// page, or "" for none.
func newServer(p graphProject, page string, logw io.Writer) (*server, error) {
	s := &server{p: p, logw: logw}
	if page != "" {
		root, err := filepath.EvalSymlinks(page)
		if err == nil {
			root, err = filepath.Abs(root)
		}
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("--page %s is not a folder", page)
		}
		s.pageRoot = root
	}
	return s, nil
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !loopbackHost(r.Host) {
		respondError(w, http.StatusForbidden, "the server answers requests for this machine only, not for the host "+strconv.Quote(r.Host))
		return
	}
	switch name := r.URL.Path; {
	case name == "/api/graph":
		s.apiGraph(w, r)
	case strings.HasPrefix(name, "/api/query/"):
		s.apiQuery(w, r, strings.TrimPrefix(name, "/api/query/"))
	case name == "/api/notes":
		s.apiNotes(w, r)
	case strings.HasPrefix(name, projectsRoute) && project.IsFolder(s.p.root):
		s.apiProject(w, r, strings.TrimPrefix(name, projectsRoute))
	case name == "/api" || strings.HasPrefix(name, "/api/"):
		respondError(w, http.StatusNotFound, "no such route; the routes are /api/graph, /api/query/<name> and /api/notes")
	default:
		s.page(w, r)
	}
}

// loopbackHost says whether the Host header of a request names this machine:
// a loopback address or localhost, with or without a port. A page on another
// site that was pointed at this server by its DNS name carries another name.
func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// allow answers 405 unless the request is one of the methods; HEAD counts
// where GET does.
func allow(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, m := range methods {
		if r.Method == m || (m == http.MethodGet && r.Method == http.MethodHead) {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	respondError(w, http.StatusMethodNotAllowed, r.Method+" is not allowed here; use "+strings.Join(methods, " or "))
	return false
}

func respondJSON(w http.ResponseWriter, status int, v any) {
	b, err := store.EncodeJSON(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	respondBytes(w, status, b)
}

// writeBytes writes an answer that is JSON already.
func respondBytes(w http.ResponseWriter, status int, b []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(b)
}

func respondError(w http.ResponseWriter, status int, msg string) {
	respondJSON(w, status, struct {
		Error string `json:"error"`
	}{msg})
}

// A problemJSON is one problem of lint, with its file relative to the graph.
type problemJSON struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// refuse answers a graph with lint errors with 409 and its problems. Any
// other error is a failure of the server.
func (s *server) refuse(w http.ResponseWriter, err error) {
	var refused *lintErrors
	if errors.Is(err, project.ErrCutShort) {
		respondError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if !errors.As(err, &refused) {
		s.fail(w, err)
		return
	}
	problems := []problemJSON{}
	for _, pr := range refused.problems {
		file := pr.Loc.File
		if rel, err := filepath.Rel(s.p.dir, file); err == nil {
			file = filepath.ToSlash(rel)
		}
		problems = append(problems, problemJSON{file, pr.Loc.Line, pr.Loc.Col, string(pr.Severity), pr.Code, pr.Msg})
	}
	respondJSON(w, http.StatusConflict, struct {
		Error    string        `json:"error"`
		Errors   int           `json:"errors"`
		Warnings int           `json:"warnings"`
		Problems []problemJSON `json:"problems"`
	}{"the graph has errors; fix them and the server answers again", refused.errors, refused.warnings, problems})
}

// fail answers a failure of the server (an unreadable file, a database that
// will not open) with 500 and writes it to the log.
func (s *server) fail(w http.ResponseWriter, err error) {
	fmt.Fprintln(s.logw, "forma:", err)
	respondError(w, http.StatusInternalServerError, err.Error())
}

// answer makes the view current, as forma query does, and runs a query on
// it. The rows of the graph it returns are the ones the view was built from,
// so their hash is the view's own: the rows are read once, and a view that
// is gone or was built from other files by the time the query opens it is
// built again, once, from a new reading. A graph with lint errors is the
// error *lintErrors. The caller holds s.mu.
func (s *server) answer(name string, args ...string) (store.Snapshot, []byte, error) {
	if err := settled(s.p.root, s.logw); err != nil {
		return store.Snapshot{}, nil, err
	}
	for attempt := 0; ; attempt++ {
		snap, err := s.p.ensureRows(s.snap, s.logw)
		if err != nil {
			return store.Snapshot{}, nil, err
		}
		s.snap = &snap
		if s.betweenReads != nil {
			s.betweenReads()
		}
		b, err := s.p.queryViewOf(snap.Hash, name, args...)
		if attempt == 0 && (errors.Is(err, store.ErrNoSuchView) || errors.Is(err, errViewMoved)) {
			continue
		}
		return snap, b, err
	}
}

// A graphView is what /api/graph answers: everything a page needs to draw
// one level of the graph without more requests.
type graphView struct {
	Diagrams map[string]store.DiagramRow `json:"diagrams,omitempty"`
	Forma    string                      `json:"forma"`
	Version  int                         `json:"version"`
	Hash     string                      `json:"hash"`
	// Product names the root of the graph, which is not among the nodes.
	Product *viewProduct `json:"product,omitempty"`
	// Project is there only in the graph of a linked project.
	Project *viewProject `json:"project,omitempty"`
	Nodes   []viewNode   `json:"nodes"`
	Edges   []viewEdge   `json:"edges"`
}

// A viewProduct is the product node: the root the nodes hang from. A page
// asks the node query for its intent and background.
type viewProduct struct {
	ID    string `json:"id"`
	Short string `json:"short"`
	Name  string `json:"name"`
}

// A viewNode is one node. Level is the level of the graph it sits on (1 the
// atlas, 2 a system, 3 a component), and Depth the number of nodes from the
// top of the graph to it, itself included; a feature sits beside the levels
// and has neither. Status is a record's own status (open, accepted, ...).
type viewNode struct {
	ID       string    `json:"id"`
	Short    string    `json:"short"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Parent   string    `json:"parent"`
	System   string    `json:"system"`
	Level    *int      `json:"level"`
	Depth    *int      `json:"depth"`
	Audience string    `json:"audience,omitempty"`
	Class    string    `json:"class,omitempty"`
	State    string    `json:"state,omitempty"`
	Status   string    `json:"status,omitempty"`
	Flagged  bool      `json:"flagged"`
	Evals    viewEvals `json:"evals"`
	// Inside rolls up the nodes nested in this one; absent when there are none.
	Inside *viewInside `json:"inside,omitempty"`
	// Links are those of a node of a project folder to other projects.
	Links []viewLink `json:"links,omitempty"`
}

// viewEvals is a node's roll-up, as the status query gives it.
type viewEvals struct {
	Status string       `json:"status"`
	Total  int          `json:"total"`
	Counts store.Counts `json:"counts"`
}

// viewInside is what is inside a node: the evals of every node nested in it,
// at any depth, counted together, and the descendants whose own roll-up is
// fail or stale, in graph order (stale_failing: those with a stale result that
// said fail, whatever their own roll-up). A system's components are inside the
// system. Features and records are not inside anything.
type viewInside struct {
	Status       string       `json:"status"`
	Counts       store.Counts `json:"counts"`
	Failing      []string     `json:"failing"`
	Stale        []string     `json:"stale"`
	StaleFailing []string     `json:"stale_failing"`
}

// rollStatus is the status of a set of counts: fail when any eval failed,
// else stale when any result is stale, else pass when there are evals and
// every one passed, else unknown.
func rollStatus(c store.Counts) string {
	total := c.Pass + c.Fail + c.Skip + c.Stale + c.Unknown
	switch {
	case c.Fail > 0:
		return store.StatusFail
	case c.Stale > 0:
		return "stale"
	case total > 0 && c.Pass == total:
		return store.StatusPass
	}
	return store.StatusUnknown
}

// A viewEdge is one reference from a node to another: Kind is requires,
// about, supersedes, superseded-by or cites. Uses are the names a requires
// edge relies on.
type viewEdge struct {
	From       string      `json:"from"`
	To         string      `json:"to"`
	Kind       string      `json:"kind"`
	Uses       []store.Use `json:"uses,omitempty"`
	Superseded bool        `json:"superseded,omitempty"`
}

func (s *server) apiGraph(w http.ResponseWriter, r *http.Request) {
	if !allow(w, r, http.MethodGet) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, answer, err := s.answer("status")
	if err != nil {
		s.refuse(w, err)
		return
	}
	var status struct {
		Nodes []struct {
			ID     string       `json:"id"`
			Status string       `json:"status"`
			Total  int          `json:"total"`
			Counts store.Counts `json:"counts"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(answer, &status); err != nil {
		s.fail(w, err)
		return
	}
	evals := map[string]viewEvals{}
	for _, n := range status.Nodes {
		evals[n.ID] = viewEvals{n.Status, n.Total, n.Counts}
	}
	view := newGraphView(snap, evals)
	view.Project = s.as
	if err := s.addLinks(&view); err != nil {
		s.refuse(w, err)
		return
	}
	if r.URL.Query().Get("diagrams") == "1" {
		view.Diagrams = snap.Diagrams
	}
	respondJSON(w, http.StatusOK, view)
}

// withoutProduct is the snapshot as the page draws it: the page opens at the
// atlas, so the product node is left out, a node that is under it has no
// parent, and an edge that ends in it is not drawn.
func withoutProduct(snap store.Snapshot) store.Snapshot {
	product := map[string]bool{}
	for _, n := range snap.Nodes {
		if n.Kind == arch.ProductKind {
			product[n.ID] = true
		}
	}
	if len(product) == 0 {
		return snap
	}
	out := snap
	out.Nodes = nil
	for _, n := range snap.Nodes {
		if product[n.ID] {
			continue
		}
		if product[n.Parent] {
			n.Parent = ""
		}
		out.Nodes = append(out.Nodes, n)
	}
	out.Edges = nil
	for _, e := range snap.Edges {
		if !product[e.Src] && !product[e.Dst] {
			out.Edges = append(out.Edges, e)
		}
	}
	return out
}

// withoutDrops leaves the drops, and the edges to them, out of the rows: the
// page draws the graph, and a drop is material for it and no part of it.
func withoutDrops(snap store.Snapshot) store.Snapshot {
	drops := map[string]bool{}
	for _, n := range snap.Nodes {
		if n.Kind == arch.DropKind {
			drops[n.ID] = true
		}
	}
	if len(drops) == 0 {
		return snap
	}
	out := snap
	out.Nodes, out.Edges = nil, nil
	for _, n := range snap.Nodes {
		if !drops[n.ID] {
			out.Nodes = append(out.Nodes, n)
		}
	}
	for _, e := range snap.Edges {
		if !drops[e.Dst] {
			out.Edges = append(out.Edges, e)
		}
	}
	return out
}

// newGraphView lays the rows of a graph out for a page.
func newGraphView(snap store.Snapshot, evals map[string]viewEvals) graphView {
	var product *viewProduct
	for _, n := range snap.Nodes {
		if n.Kind == arch.ProductKind {
			product = &viewProduct{ID: n.ID, Short: n.Short, Name: n.Name}
			break
		}
	}
	snap = withoutProduct(withoutDrops(snap))
	parent := map[string]string{}
	for _, n := range snap.Nodes {
		parent[n.ID] = n.Parent
	}
	depth := func(id string) int {
		d := 0
		for seen := map[string]bool{}; id != "" && !seen[id]; id = parent[id] {
			seen[id] = true
			d++
		}
		return d
	}
	byID := map[string]store.NodeRow{}
	for _, n := range snap.Nodes {
		byID[n.ID] = n
	}
	// level is the level of the spec: an outside node sits in the atlas, a
	// system is level 2, every other part of a system is level 3 whatever
	// its depth, and a record sits where its parent does, in the atlas when
	// it has none.
	var level func(n store.NodeRow, hops int) int
	level = func(n store.NodeRow, hops int) int {
		family, _ := arch.FamilyOf(n.Kind)
		switch {
		case n.Kind == "outside":
			return levelAtlas
		case n.Kind == "system":
			return levelSystem
		case family == arch.FamilyArchitecture:
			return levelComponent
		}
		if p, ok := byID[n.Parent]; ok && hops < len(byID) && p.Kind != "feature" {
			return level(p, hops+1)
		}
		return levelAtlas
	}
	g := graphView{Forma: graphViewFormat, Version: graphViewVersion, Hash: snap.Hash, Product: product, Nodes: []viewNode{}, Edges: []viewEdge{}}
	for _, n := range snap.Nodes {
		v := viewNode{
			ID: n.ID, Short: n.Short, Name: n.Name, Kind: n.Kind, Parent: n.Parent, System: n.System,
			Audience: n.Audience, Class: n.Class, State: n.State, Status: n.Status, Flagged: n.Flagged,
			Evals: evals[n.ID],
		}
		if v.Evals.Status == "" {
			v.Evals.Status = store.StatusUnknown
		}
		if n.Kind != "feature" {
			l, d := level(n, 0), depth(n.ID)
			v.Level, v.Depth = &l, &d
		}
		g.Nodes = append(g.Nodes, v)
	}
	// inside: every architecture node adds itself to each architecture node
	// above it, so the lists come out in graph order.
	insides := map[string]*viewInside{}
	for _, n := range snap.Nodes {
		if family, _ := arch.FamilyOf(n.Kind); family != arch.FamilyArchitecture {
			continue
		}
		own := evals[n.ID].Counts
		for hops, a := 0, byID[n.Parent]; a.ID != "" && a.ID != n.ID && hops < len(byID); hops, a = hops+1, byID[a.Parent] {
			if family, _ := arch.FamilyOf(a.Kind); family != arch.FamilyArchitecture {
				continue
			}
			in := insides[a.ID]
			if in == nil {
				in = &viewInside{Failing: []string{}, Stale: []string{}, StaleFailing: []string{}}
				insides[a.ID] = in
			}
			in.Counts.Pass += own.Pass
			in.Counts.Fail += own.Fail
			in.Counts.Skip += own.Skip
			in.Counts.Stale += own.Stale
			in.Counts.StaleFail += own.StaleFail
			in.Counts.Unknown += own.Unknown
			switch rollStatus(own) {
			case store.StatusFail:
				in.Failing = append(in.Failing, n.Name)
			case "stale":
				in.Stale = append(in.Stale, n.Name)
			}
			if own.StaleFail > 0 {
				in.StaleFailing = append(in.StaleFailing, n.Name)
			}
		}
	}
	for i := range g.Nodes {
		if in := insides[g.Nodes[i].ID]; in != nil {
			in.Status = rollStatus(in.Counts)
			g.Nodes[i].Inside = in
		}
	}
	for _, e := range snap.Edges {
		g.Edges = append(g.Edges, viewEdge{From: e.Src, To: e.Dst, Kind: e.Rel, Uses: e.Uses, Superseded: e.Superseded})
	}
	return g
}

func (s *server) apiQuery(w http.ResponseWriter, r *http.Request, name string) {
	if !allow(w, r, http.MethodGet) {
		return
	}
	if _, ok := store.QuerySpecOf(name); !ok {
		names := make([]string, len(store.Queries))
		for i, q := range store.Queries {
			names[i] = q.Name
		}
		respondError(w, http.StatusNotFound, fmt.Sprintf("%q is not a query (the queries are %s)", name, strings.Join(names, ", ")))
		return
	}
	params := r.URL.Query()
	for key := range params {
		if key != "ref" {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("%q is not a parameter of a query; its arguments are given as ref", key))
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, b, err := s.answer(name, params["ref"]...)
	switch {
	case errors.Is(err, store.ErrUsage), errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrWrongKind):
		respondError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		s.refuse(w, err)
	default:
		respondBytes(w, http.StatusOK, b)
	}
}

func (s *server) apiNotes(w http.ResponseWriter, r *http.Request) {
	if !allow(w, r, http.MethodGet, http.MethodPost) {
		return
	}
	if r.Method == http.MethodPost && !s.writable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := settled(s.p.root, s.logw); err != nil {
		s.refuse(w, err)
		return
	}
	g, problems, err := arch.Load(s.p.dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	hasErrors := false
	for _, pr := range problems {
		hasErrors = hasErrors || pr.Severity == diag.Error
	}
	if r.Method == http.MethodPost {
		s.postNote(w, r, g)
		return
	}
	params := r.URL.Query()
	for key := range params {
		if key != "node" {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("%q is not a parameter of the notes; the node is given as node", key))
			return
		}
	}
	// With errors in the graph the notes are listed as they are stored,
	// as forma note list does, but the warning has no one to read it.
	all, err := readNotes(s.p, g, hasErrors, io.Discard)
	if err != nil {
		s.fail(w, err)
		return
	}
	shown, err := notesOf(g, all, params.Get("node"))
	var bad *refError
	switch {
	case errors.As(err, &bad):
		respondError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	if shown == nil {
		shown = []store.Note{}
	}
	respondJSON(w, http.StatusOK, shown)
}

// writable checks a request that writes: it must say it is JSON, and it
// must come from this server's own page or from no page at all (a script, a
// command-line client). A page on another site can send a form to this
// address but cannot set either header, so it cannot write.
func (s *server) writable(w http.ResponseWriter, r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" && !strings.EqualFold(origin, "http://"+r.Host) {
		respondError(w, http.StatusForbidden, "writes are accepted from this server's own page only, not from the origin "+strconv.Quote(origin))
		return false
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		respondError(w, http.StatusUnsupportedMediaType, "a write is a JSON body with the content type application/json")
		return false
	}
	return true
}

// postNote writes the note a request body holds: {"node": ..., "text": ...}.
func (s *server) postNote(w http.ResponseWriter, r *http.Request, g *arch.Graph) {
	var body struct {
		Node string `json:"node"`
		Text string `json:"text"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNoteBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			respondError(w, http.StatusRequestEntityTooLarge, "the body is larger than a note may be")
			return
		}
		respondError(w, http.StatusBadRequest, "the body is not {\"node\": <ref>, \"text\": <text>}: "+err.Error())
		return
	}
	if dec.More() {
		respondError(w, http.StatusBadRequest, "the body is more than one JSON value")
		return
	}
	if body.Node == "" || strings.TrimSpace(body.Text) == "" {
		respondError(w, http.StatusBadRequest, "a note needs a node and a text")
		return
	}
	note, _, err := addNote(s.p, g, body.Node, body.Text)
	var bad *refError
	switch {
	case errors.As(err, &bad):
		respondError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		respondJSON(w, http.StatusCreated, note)
	}
}

const noPageHTML = `<!doctype html>
<meta charset="utf-8">
<title>forma serve</title>
<h1>forma serve</h1>
<p>The server is running, but no page was given to show.</p>
<p>Build a page into a folder and start the server again with
<code>forma serve --page &lt;folder&gt;</code>. In the Forma Explorer checkout,
run <code>npm ci &amp;&amp; npm run build</code>. Pass its <code>dist</code>
folder to <code>--page</code>.</p>
<p>The JSON the page reads is already here:
<a href="/api/graph">/api/graph</a>,
<code>/api/query/&lt;name&gt;?ref=&lt;ending&gt;</code> and
<a href="/api/notes">/api/notes</a>.</p>
`

// page answers a request that is not for the API: a file of the page folder,
// or the note about giving one.
func (s *server) page(w http.ResponseWriter, r *http.Request) {
	if !allow(w, r, http.MethodGet) {
		return
	}
	if s.pageRoot == "" && s.viewer != nil {
		name := r.URL.Path
		if name == "/" || name == "/prototype.html" {
			name = "/index.html"
		}
		if name != "/index.html" && name != "/prototype.js" {
			http.NotFound(w, r)
			return
		}
		body, err := fs.ReadFile(s.viewer, name[1:])
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
		w.Write(body)
		return
	}
	if s.pageRoot == "" {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, noPageHTML)
		return
	}
	file, status := s.pageFile(r.URL.Path)
	switch status {
	case http.StatusForbidden:
		http.Error(w, "that path is outside the page folder", status)
		return
	case http.StatusNotFound:
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, filepath.Base(file), info.ModTime(), f)
}

// pageFile finds the file of the page folder a URL path names: a folder
// stands for its index.html. A path with a .. segment, or one that leads
// out of the folder through a link, is refused with 403; a file that is not
// there is 404.
func (s *server) pageFile(urlPath string) (string, int) {
	if strings.ContainsAny(urlPath, "\x00\\") {
		return "", http.StatusForbidden
	}
	for _, seg := range strings.Split(urlPath, "/") {
		if seg == ".." {
			return "", http.StatusForbidden
		}
	}
	full := filepath.Join(s.pageRoot, filepath.FromSlash(path.Clean("/"+urlPath)))
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", http.StatusNotFound
	}
	if info, err := os.Stat(real); err == nil && info.IsDir() {
		real, err = filepath.EvalSymlinks(filepath.Join(real, "index.html"))
		if err != nil {
			return "", http.StatusNotFound
		}
	}
	if rel, err := filepath.Rel(s.pageRoot, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", http.StatusForbidden
	}
	if info, err := os.Stat(real); err != nil || info.IsDir() {
		return "", http.StatusNotFound
	}
	return real, http.StatusOK
}
