package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/testutil"
)

const (
	siteProject    = "PRJ-01a2b000-0000-7000-8000-000000000001"
	shopProject    = "PRJ-01a2b000-0000-7000-8000-000000000002"
	nowhereProject = "PRJ-01a2b000-0000-7000-8000-0000000000ff"

	shopRun  = "EXP-01a2b000-0000-7000-8000-0000000000a1"
	shopStop = "EXP-01a2b000-0000-7000-8000-0000000000a2"
	shopGone = "EXP-01a2b000-0000-7000-8000-0000000000a3"

	shopProductID = "PROD-01a2b001-0000-7000-8000-000000000001"
	shopAPI       = "SYS-01a2b001-0000-7000-8000-000000000002"
	shopStore     = "LIB-01a2b001-0000-7000-8000-000000000003"
)

// A linkedHome is two projects of a home whose files and commits are the same
// on every run: site, which links, and shop, which exposes run and stop.
type linkedHome struct {
	t          *testing.T
	site, shop string // the project folders
	graph      testutil.Graph
}

func writeProjectFolder(t *testing.T, home, id, name string, nodes ...testutil.Node) (string, testutil.Graph) {
	t.Helper()
	dir := filepath.Join(home, "projects", name)
	g := testutil.WriteGraph(t, filepath.Join(dir, "graph"), nodes...)
	testutil.Write(t, dir, map[string]string{".gitignore": ".forma/\n"})
	writeVersion(t, dir, id, name, "0.1.0")
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir, g
}

func writeVersion(t *testing.T, dir, id, name, version string) {
	t.Helper()
	testutil.Write(t, dir, map[string]string{"project.json": `{
  "forma": "project",
  "version": 1,
  "id": "` + id + `",
  "name": "` + name + `",
  "project_version": "` + version + `",
  "repositories": []
}
`})
}

func newLinkedHome(t *testing.T) *linkedHome {
	t.Helper()
	h, _ := projectSetup(t)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-02T03:04:05Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-02T03:04:05Z")

	product := testutil.Node{Name: "product", Kind: "product", ID: shopProductID}
	api := testutil.System("api")
	api.ID = shopAPI
	api.Props["exposes"] = []any{
		map[string]any{"id": shopRun, "names": []any{"run"}, "promise": "Starts a run."},
		map[string]any{"id": shopStop, "names": []any{"stop"}, "promise": "Stops a run."},
	}
	store := testutil.Lib("store", "api")
	store.ID = shopStore
	shop, _ := writeProjectFolder(t, h.Dir, shopProject, "shop", product, api, store)
	first := commitAll(t, project.Project{Dir: shop})
	replaceIn(t, filepath.Join(shop, "graph", shopAPI, "node.json"), "Starts a run.", "Starts a run and names it.")
	writeVersion(t, shop, shopProject, "shop", "0.2.0")
	second := commitAll(t, project.Project{Dir: shop})

	link := func(name, to, item, follow, version, commit string) testutil.Node {
		n := testutil.Lib(name, "app")
		n.Props["requires"] = []any{map[string]any{"project": to, "item": item, "follow": follow,
			"checked": map[string]any{"version": version, "commit": commit}}}
		return n
	}
	site, g := writeProjectFolder(t, h.Dir, siteProject, "site", testutil.System("app"),
		link("current", shopProject, shopStop, "latest", "0.2.0", second),
		link("behind", shopProject, shopRun, "pinned", "0.1.0", first),
		link("broken", shopProject, shopGone, "latest", "0.2.0", second),
		link("unresolved", nowhereProject, shopRun, "latest", "0.1.0", first),
		testutil.Lib("plain", "app"))
	commitAll(t, project.Project{Dir: site})
	return &linkedHome{t: t, site: site, shop: shop, graph: g}
}

// checkFixture compares an answer with a kept one, which a page's tests copy.
func checkFixture(t *testing.T, fixture string, got []byte) {
	t.Helper()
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
		t.Errorf("%s is not what the server answers now; run this test with -update and check the page's tests\n%s", fixture, got)
	}
}

// What a server of a project with links answers, for its own graph and for the
// linked project's, is kept in testdata/serve/linked*.json for the page's
// tests. Run go test ./internal/cli -run TestServeLinkedFixtures -update after
// a change to the format.
func TestServeLinkedFixtures(t *testing.T) {
	fixtures, err := filepath.Abs("testdata/serve")
	if err != nil {
		t.Fatal(err)
	}
	p := newLinkedHome(t)
	s := serveOf(t, p.site)
	get := func(path string) []byte {
		w := ask(s, http.MethodGet, path, "")
		wantStatus(t, w, http.StatusOK)
		return w.Body.Bytes()
	}
	of := "/api/projects/" + shopProject + "/"
	checkFixture(t, filepath.Join(fixtures, "linked.graph-view.json"), get("/api/graph"))
	checkFixture(t, filepath.Join(fixtures, "linked-project.graph-view.json"), get(of+"graph"))
	answers := map[string]json.RawMessage{}
	for _, path := range []string{
		"/api/query/node?ref=app.current",
		"/api/query/node?ref=app.behind",
		"/api/query/node?ref=app.broken",
		"/api/query/node?ref=app.unresolved",
		of + "query/node?ref=" + shopProductID,
		of + "query/node?ref=" + shopAPI,
		of + "query/neighbours?ref=" + shopAPI,
	} {
		answers[path] = get(path)
	}
	b, err := store.EncodeJSON(answers)
	if err != nil {
		t.Fatal(err)
	}
	checkFixture(t, filepath.Join(fixtures, "linked.queries.json"), b)

	for folder, dir := range map[string]string{"site": p.site, "shop": p.shop} {
		if got := gitOut(t, dir, "status", "--porcelain", "--untracked-files=all"); got != "" {
			t.Errorf("%s changed:\n%s", folder, got)
		}
	}
	if _, err := os.Stat(filepath.Join(p.shop, ".forma")); !os.IsNotExist(err) {
		t.Errorf("a .forma folder was made in the other project: %v", err)
	}
}

func TestServeOtherProject(t *testing.T) {
	p := newLinkedHome(t)
	s := serveOf(t, p.site)
	of := "/api/projects/" + shopProject + "/"

	w := ask(s, http.MethodGet, of+"notes", "")
	wantStatus(t, w, http.StatusOK)
	if got := strings.TrimSpace(w.Body.String()); got != "[]" {
		t.Errorf("notes %q", got)
	}
	wantStatus(t, ask(s, http.MethodPost, of+"notes", `{"node":"api","text":"x"}`, "Content-Type", "application/json"), http.StatusMethodNotAllowed)
	wantStatus(t, ask(s, http.MethodPost, of+"graph", ""), http.StatusMethodNotAllowed)
	wantError(t, ask(s, http.MethodGet, "/api/projects/"+nowhereProject+"/graph", ""), http.StatusNotFound, "no project of this machine")
	for _, path := range []string{"/api/projects/shop/graph", "/api/projects/..%2Fshop/graph", of + "other"} {
		wantError(t, ask(s, http.MethodGet, path, ""), http.StatusNotFound, "no such route")
	}

	// An edit of the other graph is read, and an error in it is told.
	manifest := filepath.Join(p.shop, "graph", shopStore, "node.json")
	before := readFile(t, manifest)
	wantStatus(t, ask(s, http.MethodGet, of+"graph", ""), http.StatusOK)
	replaceIn(t, manifest, `"library"`, `"nothing"`)
	w = ask(s, http.MethodGet, of+"graph", "")
	wantError(t, w, http.StatusConflict, "the graph has errors")
	if !strings.Contains(w.Body.String(), `"file": "`+shopStore+`/node.json"`) {
		t.Errorf("problems %s", w.Body.String())
	}
	if err := os.WriteFile(manifest, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}

	testutil.Write(t, p.shop, map[string]string{"project.json": "{"})
	wantError(t, ask(s, http.MethodGet, of+"graph", ""), http.StatusNotFound, "project.json")
	// The served graph still answers, and its links say why they do not.
	w = ask(s, http.MethodGet, "/api/graph", "")
	wantStatus(t, w, http.StatusOK)
	if strings.Contains(w.Body.String(), `"state": "current"`) || !strings.Contains(w.Body.String(), `"state": "unresolved"`) {
		t.Errorf("links of a broken project: %s", w.Body.String())
	}
}

// recordGit puts a git before the real one that writes each call to a file,
// and returns a function that reads and clears the calls.
func recordGit(t *testing.T) func() []string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$*\" >>'" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		b, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		_ = os.Remove(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

// The page asks for the graph every two seconds: the history of a linked
// project is read once for each of its commits, not once for each link and
// request.
func TestServeLinksKeepHistory(t *testing.T) {
	p := newLinkedHome(t)
	for _, version := range []string{"0.3.0", "0.4.0", "0.5.0"} {
		writeVersion(t, p.shop, shopProject, "shop", version)
		commitAll(t, project.Project{Dir: p.shop})
	}
	calls := recordGit(t)
	s := serveOf(t, p.site)
	get := func() string {
		w := ask(s, http.MethodGet, "/api/graph", "")
		wantStatus(t, w, http.StatusOK)
		return w.Body.String()
	}
	walks := func(list []string) (out []string) {
		for _, call := range list {
			for _, word := range []string{" log ", " cat-file ", " merge-base ", " archive "} {
				if strings.Contains(call, word) {
					out = append(out, call)
				}
			}
		}
		return out
	}

	first := get()
	read := map[string]bool{}
	for _, call := range walks(calls()) {
		if _, blob, ok := strings.Cut(call, " cat-file blob "); ok {
			if read[blob] {
				t.Errorf("read twice in one request: %s", blob)
			}
			read[blob] = true
		}
	}
	if len(read) == 0 {
		t.Fatal("the recorder saw no version read")
	}
	if again := get(); again != first {
		t.Errorf("the second answer differs:\n%s", again)
	}
	if got := walks(calls()); len(got) != 0 {
		t.Errorf("the history was walked again:\n%s", strings.Join(got, "\n"))
	}

	// A new commit of the other project is read.
	writeVersion(t, p.shop, shopProject, "shop", "0.6.0")
	commitAll(t, project.Project{Dir: p.shop})
	if got := get(); !strings.Contains(got, `"versions_behind": 5`) {
		t.Errorf("after a new version: %s", got)
	}
}

// A graph beside its code has no routes to other projects and no links.
func TestServeBesideCodeKnowsNoProjects(t *testing.T) {
	p := newLinkedHome(t)
	dir := testutil.Copy(t, filepath.Join(p.site, "graph"))
	beside := t.TempDir()
	if err := os.Rename(dir, filepath.Join(beside, "graph")); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, beside, map[string]string{"project.json": `{"name": "another program's"}`})
	s := serveOf(t, beside)
	w := ask(s, http.MethodGet, "/api/graph", "")
	wantStatus(t, w, http.StatusOK)
	if strings.Contains(w.Body.String(), `"links"`) {
		t.Errorf("links beside code: %s", w.Body.String())
	}
	wantError(t, ask(s, http.MethodGet, "/api/projects/"+shopProject+"/graph", ""), http.StatusNotFound,
		"no such route; the routes are /api/graph, /api/query/<name> and /api/notes")
}
