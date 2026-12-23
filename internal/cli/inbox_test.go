package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/testutil"
)

func post(h http.Handler, target string, body any, header ...string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	return ask(h, http.MethodPost, target, string(b), append([]string{"Content-Type", "application/json"}, header...)...)
}

type inboxAnswer struct {
	Drops, Changes []struct {
		ID, Name, Status, Undo, From string
		Unplaced                     []struct{ First, Last int }
	}
}

type changeAnswer struct {
	ID, Name, Status, Hash, Text, Undo, Notes, Why, Diff string
	Applies                                              bool
	Drop                                                 *struct {
		Name, Status string
		Lines        []string
	}
	Report struct {
		Items []struct{ Name, Part, Mark, Words string }
	}
	Files []struct {
		Path, Node, Name, Kind string
		Before, After          *string
	}
}

func readChangeSet(t *testing.T, h http.Handler, ref string) changeAnswer {
	t.Helper()
	w := ask(h, http.MethodGet, "/api/change?ref="+ref, "")
	wantStatus(t, w, http.StatusOK)
	var a changeAnswer
	decode(t, w, &a)
	return a
}

// proposedDrop is a server of the game engine with the change set "zero", made
// from the drop "talk".
func proposedDrop(t *testing.T) (*server, string) {
	t.Helper()
	dir, set := drafted(t)
	if code, _, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", dir); code != ExitOK {
		t.Fatal(errw)
	}
	return serveOf(t, dir), dir
}

func TestServeInboxTakesADrop(t *testing.T) {
	s, dir := lendingDesk(t)
	before := graphBytes(t, dir)
	text := "One thought.\r\n\n\tTabs, \u00e9 and no end of line"
	w := post(s, "/api/inbox", map[string]string{"text": text, "file": "notes.v1.md"})
	wantStatus(t, w, http.StatusCreated)
	var made struct{ ID, Name, Status string }
	decode(t, w, &made)
	if made.Name != "notes-v1" || made.Status != "new" {
		t.Errorf("made %+v", made)
	}
	kept, err := os.ReadFile(filepath.Join(dir, "graph", made.ID, "text.md"))
	if err != nil || string(kept) != text {
		t.Errorf("kept %q %v", kept, err)
	}
	wantStatus(t, post(s, "/api/inbox", map[string]string{"text": "Two.", "name": "second"}), http.StatusCreated)

	var in inboxAnswer
	decode(t, ask(s, http.MethodGet, "/api/inbox", ""), &in)
	if len(in.Drops) != 2 || in.Drops[0].Name != "notes-v1" || in.Drops[1].Name != "second" || len(in.Changes) != 0 {
		t.Errorf("inbox %+v", in)
	}
	if !reflect.DeepEqual(design(graphBytes(t, dir)), design(before)) {
		t.Error("a drop changed another node")
	}
}

func TestServeInboxRefusals(t *testing.T) {
	s, dir := lendingDesk(t)
	before := graphBytes(t, dir)
	typed := []string{"Content-Type", "application/json"}
	for _, c := range []struct {
		name, body string
		header     []string
		status     int
		want       string
	}{
		{"empty", `{"text":" \n"}`, typed, http.StatusBadRequest, "empty"},
		{"a bad name", `{"text":"x","name":"a.b"}`, typed, http.StatusBadRequest, "cannot be a name"},
		{"a used name", `{"text":"x","name":"lending"}`, typed, http.StatusBadRequest, "already used"},
		{"another field", `{"text":"x","status":"processed"}`, typed, http.StatusBadRequest, "the body is not"},
		{"two values", `{"text":"x"}{"text":"y"}`, typed, http.StatusBadRequest, "more than one"},
		{"not UTF-8", "{\"text\":\"\xff\"}", typed, http.StatusBadRequest, "not UTF-8"},
		{"too large", `{"text":"` + strings.Repeat("x", maxDropBody) + `"}`, typed, http.StatusRequestEntityTooLarge, "larger than a drop"},
		{"a form", `{"text":"x"}`, []string{"Content-Type", "text/plain"}, http.StatusUnsupportedMediaType, "application/json"},
		{"another site", `{"text":"x"}`, append([]string{"Origin", "https://example.org"}, typed...), http.StatusForbidden, "own page only"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantError(t, ask(s, http.MethodPost, "/api/inbox", c.body, c.header...), c.status, c.want)
		})
	}
	if !reflect.DeepEqual(graphBytes(t, dir), before) {
		t.Error("a refused drop changed the graph")
	}
	wantStatus(t, ask(s, http.MethodDelete, "/api/inbox", ""), http.StatusMethodNotAllowed)
}

func TestServeInboxWorksOnAGraphWithErrors(t *testing.T) {
	s, dir := lendingDesk(t)
	editNode(t, dir, "lending.loans", func(m map[string]any) { m["needs"] = "more" })
	wantStatus(t, ask(s, http.MethodGet, "/api/graph", ""), http.StatusConflict)
	wantStatus(t, post(s, "/api/inbox", map[string]string{"text": "A thought."}), http.StatusCreated)
	wantStatus(t, ask(s, http.MethodGet, "/api/inbox", ""), http.StatusOK)
}

func TestServeChangeBeforeAndAfter(t *testing.T) {
	s, dir := proposedDrop(t)
	before := graphBytes(t, dir)
	c := readChangeSet(t, s, "zero")
	if c.Status != "open" || !c.Applies || c.Undo != "cheap" || c.Text != "Zero has no direction." || c.Hash == "" || c.Diff == "" {
		t.Errorf("change %+v", c)
	}
	if c.Drop == nil || c.Drop.Name != "talk" || c.Drop.Status != "processed" || !strings.Contains(c.Drop.Lines[2], "pooled") {
		t.Errorf("drop %+v", c.Drop)
	}
	marks := map[string]int{}
	for _, it := range c.Report.Items {
		marks[it.Mark]++
	}
	if marks["stated"] == 0 || marks["inferred"] == 0 {
		t.Errorf("marks %v", marks)
	}
	seen := map[string]bool{}
	for _, f := range c.Files {
		switch f.Name {
		case "engine.math.vector":
			if f.Before == nil || f.After == nil || strings.Contains(*f.Before, "no direction") || !strings.Contains(*f.After, "no direction") {
				t.Errorf("%s is not before and after", f.Path)
			}
		case "engine.pooled":
			if f.Before != nil || f.After == nil || f.Kind != "decision" {
				t.Errorf("%s is not an added file", f.Path)
			}
		}
		seen[f.Name] = true
	}
	if !seen["engine.math.vector"] || !seen["engine.pooled"] {
		t.Errorf("files %v", seen)
	}
	if !reflect.DeepEqual(graphBytes(t, dir), before) {
		t.Error("reading a change set changed the graph")
	}
	var in inboxAnswer
	decode(t, ask(s, http.MethodGet, "/api/inbox", ""), &in)
	if len(in.Changes) != 1 || in.Changes[0].From != in.Drops[0].ID || in.Changes[0].Status != "open" {
		t.Errorf("inbox %+v", in)
	}
}

func TestServeChangeIsAcceptedWhole(t *testing.T) {
	s, dir := proposedDrop(t)
	c := readChangeSet(t, s, "zero")
	wantStatus(t, post(s, "/api/change", map[string]string{"ref": c.ID, "status": "accepted", "hash": c.Hash}), http.StatusOK)
	if got := manifestAt(t, dir, "zero")["status"]; got != "accepted" {
		t.Errorf("status %v", got)
	}
	nodeByPath(t, dir, "engine.pooled")
	// it is read afterwards by its diff: the graph has moved on
	if c = readChangeSet(t, s, "zero"); c.Status != "accepted" || c.Applies || len(c.Files) != 0 || c.Diff == "" {
		t.Errorf("afterwards %+v", c)
	}
	wantError(t, post(s, "/api/change", map[string]string{"ref": c.ID, "status": "rejected", "hash": c.Hash}), http.StatusUnprocessableEntity, "accepted")
}

func TestServeChangeIsSentBackWithNotes(t *testing.T) {
	s, dir := proposedDrop(t)
	before := design(graphBytes(t, dir))
	c := readChangeSet(t, s, "zero")
	wantStatus(t, post(s, "/api/change", map[string]string{"ref": c.ID, "status": "rejected", "hash": c.Hash, "notes": " Not pooled.\n"}), http.StatusOK)
	if !reflect.DeepEqual(design(graphBytes(t, dir)), before) {
		t.Error("a change set that was sent back changed the design")
	}
	if got := manifestAt(t, dir, "talk")["status"]; got != "new" {
		t.Errorf("the drop is %v", got)
	}
	if c = readChangeSet(t, s, "zero"); c.Status != "rejected" || c.Notes != "Not pooled." {
		t.Errorf("afterwards %+v", c)
	}
}

func TestServeChangeRefusals(t *testing.T) {
	s, dir := proposedDrop(t)
	c := readChangeSet(t, s, "zero")
	before := graphBytes(t, dir)
	yes := func(over ...string) map[string]string {
		m := map[string]string{"ref": c.ID, "status": "accepted", "hash": c.Hash}
		for i := 0; i < len(over); i += 2 {
			m[over[i]] = over[i+1]
		}
		return m
	}
	for _, r := range []struct {
		name   string
		body   map[string]string
		header []string
		status int
		want   string
	}{
		{"no hash", yes("hash", ""), nil, http.StatusBadRequest, "give its hash"},
		{"another hash", yes("hash", "0"), nil, http.StatusPreconditionFailed, "read it again"},
		{"another status", yes("status", "open"), nil, http.StatusBadRequest, "accepted or rejected"},
		{"accepted with notes", yes("notes", "But not this part."), nil, http.StatusBadRequest, "accepted as it is"},
		{"no change set", yes("ref", "engine.math.vector"), nil, http.StatusBadRequest, "holds no change set"},
		{"a drop", yes("ref", "talk"), nil, http.StatusBadRequest, "holds no change set"},
		{"no such node", yes("ref", "nowhere"), nil, http.StatusBadRequest, "nowhere"},
		{"another site", yes(), []string{"Origin", "https://example.org"}, http.StatusForbidden, "own page only"},
	} {
		t.Run(r.name, func(t *testing.T) {
			wantError(t, post(s, "/api/change", r.body, r.header...), r.status, r.want)
		})
	}
	if !reflect.DeepEqual(graphBytes(t, dir), before) {
		t.Error("a refused answer changed the graph")
	}
	wantError(t, ask(s, http.MethodGet, "/api/change", ""), http.StatusBadRequest, "one ref")
	wantError(t, ask(s, http.MethodGet, "/api/change?ref=zero&ref=talk", ""), http.StatusBadRequest, "one ref")
}

// The answer repeats what was read: one given to a change set that was edited
// after it was read applies nothing.
func TestServeChangeThatMovedIsReadAgain(t *testing.T) {
	s, dir := proposedDrop(t)
	c := readChangeSet(t, s, "zero")
	if err := os.WriteFile(filepath.Join(dir, "graph", c.ID, "text.md"), []byte("Something else."), 0o644); err != nil {
		t.Fatal(err)
	}
	wantError(t, post(s, "/api/change", map[string]string{"ref": c.ID, "status": "accepted", "hash": c.Hash}), http.StatusPreconditionFailed, "read it again")
	c = readChangeSet(t, s, "zero")
	wantStatus(t, post(s, "/api/change", map[string]string{"ref": c.ID, "status": "accepted", "hash": c.Hash}), http.StatusOK)
}

func TestServeChangeThatDoesNotApply(t *testing.T) {
	s, dir := proposedDrop(t)
	editNode(t, dir, "engine.math.vector", func(m map[string]any) { m["invariants"] = []any{"Something else holds."} })
	c := readChangeSet(t, s, "zero")
	if c.Applies || c.Why == "" || len(c.Files) != 0 {
		t.Errorf("change %+v", c)
	}
	before := graphBytes(t, dir)
	wantError(t, post(s, "/api/change", map[string]string{"ref": c.ID, "status": "accepted", "hash": c.Hash}), http.StatusUnprocessableEntity, "cannot be applied")
	if !reflect.DeepEqual(graphBytes(t, dir), before) {
		t.Error("a change that does not apply changed the graph")
	}
}

// What the inbox routes answer for the lending desk with the nodes of
// testdata/serve-inbox added is testdata/serve/lending-desk.inbox.json, one object
// whose keys are the request paths, so that a page's tests can read it. Run go
// test ./internal/cli -run TestServeInboxFixture -update after a change to the
// format.
func TestServeInboxFixture(t *testing.T) {
	fixture, err := filepath.Abs("testdata/serve/lending-desk.inbox.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := testutil.Copy(t, graphExample)
	if err := os.CopyFS(filepath.Join(dir, "graph"), os.DirFS("testdata/serve-inbox")); err != nil {
		t.Fatal(err)
	}
	s := serveOf(t, dir)
	answers := map[string]json.RawMessage{}
	for _, path := range []string{"/api/inbox", "/api/change?ref=overdue-books"} {
		w := ask(s, http.MethodGet, path, "")
		wantStatus(t, w, http.StatusOK)
		answers[path] = json.RawMessage(w.Body.Bytes())
	}
	got, err := store.EncodeJSON(answers)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(fixture, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("%s is not what the routes answer now; run this test with -update and check the page's tests", fixture)
	}
}
