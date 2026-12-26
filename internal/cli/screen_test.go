package cli

// The source of the terminal screen, asked without a terminal.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/testutil"
)

// A screen is the source of one project's screen.
type screen struct {
	t *testing.T
	*screenSource
}

func screenOf(t *testing.T, h project.Home, p project.Project) screen {
	t.Helper()
	set := flag.NewFlagSet("", flag.ContinueOnError)
	return screen{t, &screenSource{home: h, id: p.ID, viewer: addViewerFlags(set)}}
}

func (s screen) index() etui.Index {
	s.t.Helper()
	ix, err := s.Index(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	return ix
}

func (s screen) items(view, parent string) []etui.Item {
	s.t.Helper()
	items, err := s.Items(context.Background(), view, parent)
	if err != nil {
		s.t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, i := range items {
		if i.ID == "" || seen[i.ID] {
			s.t.Fatalf("%s: the ID %q is empty or used twice", view, i.ID)
		}
		seen[i.ID] = true
	}
	return items
}

func (s screen) detail(view, id string) string {
	s.t.Helper()
	text, err := s.Detail(context.Background(), view, id)
	if err != nil {
		s.t.Fatal(err)
	}
	return text
}

// titles is the items as "title [status]", one a line.
func titles(items []etui.Item) string {
	var b strings.Builder
	for _, i := range items {
		fmt.Fprintf(&b, "%s [%s]\n", i.Title, i.Status)
	}
	return b.String()
}

func shows(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("no %q in:\n%s", part, text)
		}
	}
}

// oneProject makes a project of a new repository and puts the graph written by
// write in its folder, committed.
func oneProject(t *testing.T, write func(dir string)) (project.Home, project.Project, string) {
	t.Helper()
	h, _ := projectSetup(t)
	repo := codeRepo(t, "desk")
	gitOut(t, repo, "commit", "--quiet", "--allow-empty", "-m", "start")
	mustRun(t, "project", "new")
	p := listed(t, h)[0]
	dir := filepath.Join(p.Dir, project.GraphDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	write(dir)
	commitAll(t, p)
	return h, p, repo
}

func lendingProject(t *testing.T) (project.Home, project.Project, string) {
	t.Helper()
	example := testutil.Copy(t, graphExample)
	return oneProject(t, func(dir string) {
		if err := os.CopyFS(dir, os.DirFS(filepath.Join(example, "graph"))); err != nil {
			t.Fatal(err)
		}
		// The placement names folders of the example, which this repository has not.
		if err := os.Remove(filepath.Join(dir, "placement.json")); err != nil {
			t.Fatal(err)
		}
	})
}

func screenQuery(t *testing.T, p project.Project, answer any, args ...string) {
	t.Helper()
	out := mustRun(t, append([]string{"query", p.Dir}, args...)...)
	if err := json.Unmarshal([]byte(out), answer); err != nil {
		t.Fatal(err)
	}
}

// walkTree gives every node of the thread view.
func (s screen) walkTree() map[string]etui.Item {
	s.t.Helper()
	out := map[string]etui.Item{}
	var walk func(string)
	walk = func(parent string) {
		for _, i := range s.items(viewThread, parent) {
			out[i.ID] = i
			if i.Branch {
				walk(i.ID)
			}
		}
	}
	walk("")
	return out
}

func TestScreenThreadAndQueueAreTheQueries(t *testing.T) {
	h, p, _ := lendingProject(t)
	s := screenOf(t, h, p)
	ix := s.index()
	if len(ix.Views) != 3 || len(ix.Actions) != 2 {
		t.Fatalf("%+v", ix)
	}

	var status struct {
		Nodes []struct{ ID, Kind, Name string }
	}
	screenQuery(t, p, &status, "status")
	tree := s.walkTree()
	if len(tree) != len(status.Nodes) {
		t.Errorf("%d items of %d nodes", len(tree), len(status.Nodes))
	}

	var queue struct {
		Queue []struct{ ID, Kind, Name string }
	}
	screenQuery(t, p, &queue, "queue")
	items := s.items(viewQueue, "")
	if len(items) != len(queue.Queue) || len(items) == 0 {
		t.Fatalf("%d items, %d in the queue", len(items), len(queue.Queue))
	}
	for i, q := range queue.Queue {
		if items[i].ID != q.ID || items[i].Status != q.Kind || !strings.HasPrefix(items[i].Title, q.Name) {
			t.Errorf("%d: %+v, the queue has %+v", i, items[i], q)
		}
		detail := s.detail(viewQueue, q.ID)
		shows(t, detail, q.ID, "About\n", "Answers\n")
	}

	features := 0
	for _, n := range status.Nodes {
		text := s.detail(viewThread, n.ID)
		switch n.Kind {
		case "feature":
			features++
			var thread struct {
				Components []struct {
					Name  string
					Depth int
				}
			}
			screenQuery(t, p, &thread, "thread", n.ID)
			for _, c := range thread.Components {
				shows(t, text, fmt.Sprintf("  %d  %s (", c.Depth, c.Name))
			}
			shows(t, text, "System\n", "Used by\n", "Relies on\n", "Specs generated from it\n", "generated/specs/")
		case "library", "service", "data-model", "command-line":
			var on struct {
				Features []struct{ Name string }
			}
			screenQuery(t, p, &on, "dependents", n.ID)
			for _, f := range on.Features {
				shows(t, text, "feature "+f.Name+", ")
			}
			shows(t, text, "generated/specs/"+n.Name+".md  missing")
		}
	}
	if features == 0 {
		t.Fatal("no feature")
	}
}

func TestScreenStaleIsWhatUnitsSaysIsNotBuilt(t *testing.T) {
	h, p, _ := lendingProject(t)
	s := screenOf(t, h, p)
	s.index()
	sections := titles(s.items(viewStale, ""))
	shows(t, sections, "Never built or stale (", "Stale results (0) [none]", "Specs not current (", "Broken links (0) [none]",
		"Behind, not stale (0) [none]")

	words := map[string]string{"never": "never built", "changed": "changed", "undone": "its code was removed or reverted"}
	want := map[string]string{}
	for _, u := range unitsAnswer(t, p.ID).Units {
		if u.Built.State != "built" {
			want[u.Unit.Unit] = words[u.Built.State]
		}
	}
	items := s.items(viewStale, "build")
	if len(want) == 0 || len(items) != len(want) {
		t.Errorf("%d items, forma units has %d", len(items), len(want))
	}
	for _, i := range items {
		if want[i.Title] != i.Status {
			t.Errorf("%s: %q, forma units says %q", i.Title, i.Status, want[i.Title])
		}
		shows(t, s.detail(viewStale, i.ID), "Why: "+i.Status)
	}

	// Specs that are generated are no longer listed, and r reads that.
	mustRun(t, "spec", p.Dir)
	if got := titles(s.items(viewStale, "")); !strings.Contains(got, "Specs not current (") || strings.Contains(got, "Specs not current (0)") {
		t.Errorf("before the refresh:\n%s", got)
	}
	s.index()
	shows(t, titles(s.items(viewStale, "")), "Specs not current (0) [none]")

	// Results of another graph are stale.
	mustRun(t, "evals", p.Dir)
	var doc struct {
		Evals []struct{ ID string }
	}
	evals := readFile(t, filepath.Join(p.Dir, "generated", "evals.json"))
	if err := json.Unmarshal([]byte(evals), &doc); err != nil {
		t.Fatal(err)
	}
	results := filepath.Join(t.TempDir(), "results.json")
	testutil.Write(t, filepath.Dir(results), map[string]string{"results.json": fmt.Sprintf(
		`{"forma":"results","version":1,"runner":"r","graph":"0000","results":[{"id":%q,"status":"fail"}]}`, doc.Evals[0].ID)})
	mustRun(t, "results", p.Dir, results)
	s.index()
	shows(t, titles(s.items(viewStale, "results")), "[stale, had failed]")

	// A repository with no commit checked out is not said to be never built.
	head := strings.TrimSpace(gitIn(t, p.Repositories[0].Path, "symbolic-ref", "HEAD"))
	gitIn(t, p.Repositories[0].Path, "symbolic-ref", "HEAD", "refs/heads/none")
	s.index()
	for _, i := range s.items(viewStale, "build") {
		if i.Status != "cannot tell" {
			t.Fatalf("%+v", i)
		}
		shows(t, s.detail(viewStale, i.ID), "it has no commit to build from")
	}
	gitIn(t, p.Repositories[0].Path, "symbolic-ref", "HEAD", head)

	// A repository that is gone says so, and the rest still works.
	if err := os.RemoveAll(p.Repositories[0].Path); err != nil {
		t.Fatal(err)
	}
	s.index()
	got := titles(s.items(viewStale, ""))
	shows(t, got, "Repositories not on this machine (1)", "Specs not current (0)")
	for _, i := range s.items(viewStale, "build") {
		if i.Status != "cannot tell" {
			t.Fatalf("%+v", i)
		}
		shows(t, s.detail(viewStale, i.ID), "not on this machine")
	}
	if len(s.walkTree()) == 0 || len(s.items(viewQueue, "")) == 0 {
		t.Error("the other views are empty")
	}
	code, out, errw := run("project", "open", p.ID)
	if code != ExitProblems || errw != "" {
		t.Errorf("exit %d %q", code, errw)
	}
	shows(t, out, "Repositories not on this machine (1):", "cannot tell")
}

func TestScreenOfAGraphThatDoesNotLoad(t *testing.T) {
	h, p, _ := oneProject(t, func(dir string) {
		testutil.WriteGraph(t, dir, testutil.System("app"), testutil.Lib("core", "app"))
		testutil.Write(t, dir, map[string]string{"LIB-01a27f60-0000-7000-8000-000000000099/node.json": "{"})
	})
	s := screenOf(t, h, p)
	s.index()
	for _, view := range []string{viewThread, viewQueue} {
		items := s.items(view, "")
		if len(items) != 1 || items[0].Status != "error" || !strings.Contains(items[0].Title, "the graph has errors") {
			t.Fatalf("%s: %+v", view, items)
		}
		shows(t, s.detail(view, items[0].ID), "error", "errors, ")
	}
	got := titles(s.items(viewStale, ""))
	shows(t, got, "Never built or stale [cannot tell]", "Broken links [cannot tell]")
	shows(t, s.detail(viewStale, "build"), "the graph has errors")
	code, out, _ := run("project", "open", p.ID)
	if code != ExitProblems || strings.Count(out, "forma: the graph has errors") != 1 {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestScreenEmptyGraphAndSeveralRepositories(t *testing.T) {
	h, _ := projectSetup(t)
	codeRepo(t, "app")
	mustRun(t, "project", "new")
	p := listed(t, h)[0]
	s := screenOf(t, h, p)
	s.index()
	// A new project's graph holds its product node at most.
	if len(s.items(viewThread, "")) > 1 || len(s.items(viewQueue, "")) != 0 {
		t.Error("an empty graph has items")
	}
	got := titles(s.items(viewStale, ""))
	shows(t, got, "Never built or stale (0) [none]", "Broken links (0) [none]")
	shows(t, mustRun(t, "project", "open", "app"), "Nothing waits on you and nothing is stale.")

	tool := codeRepo(t, "tool")
	mustRun(t, "project", "add", "app", tool)
	dir := filepath.Join(p.Dir, project.GraphDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	testutil.WriteGraph(t, dir, testutil.System("app"), testutil.Lib("core", "app"))
	s.index()
	items := s.items(viewStale, "build")
	if len(items) != 1 || items[0].Status != "cannot tell" {
		t.Fatalf("%+v", items)
	}
	shows(t, s.detail(viewStale, items[0].ID), "placement.json")
}

func TestScreenProposalShowsItsEdits(t *testing.T) {
	h, p, _ := oneProject(t, func(dir string) {
		testutil.WriteGraph(t, dir, testutil.System("app"), testutil.Lib("core", "app"))
	})
	changed := testutil.Copy(t, filepath.Join(p.Dir, project.GraphDir))
	replaceIn(t, filepath.Join(changed, "SYS-01a27f60-0000-7000-8000-000000000002", "node.json"), `"intent": "i"`, `"intent": "another"`)
	mustRun(t, "propose", "--name", "reword", "--undo", "cheap", p.Dir, changed)
	s := screenOf(t, h, p)
	s.index()
	items := s.items(viewQueue, "")
	if len(items) != 1 || items[0].Status != "proposal" {
		t.Fatalf("%+v", items)
	}
	shows(t, s.detail(viewQueue, items[0].ID), "Accept the proposal.", "Edits: they apply", "Nodes it touches, as proposed",
		"changed app (system)", `+  "intent": "another"`)
}

// Names and notes are anyone's text. The screen cleans what it draws; the
// plain overview cleans its own lines.
func TestScreenHostileText(t *testing.T) {
	const hostile = "clear\x1b[2Jthe\r\nscreen\u202eevil"
	h, p, _ := oneProject(t, func(dir string) {
		testutil.WriteGraph(t, dir, testutil.System("app"), testutil.Node{Name: "open", Kind: "question", Props: map[string]any{
			"about": []any{"@app"}, "status": "open", "intent": hostile, "options": []any{hostile}, "undo": "cheap",
		}})
	})
	s := screenOf(t, h, p)
	s.index()
	items := s.items(viewQueue, "")
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	shows(t, s.detail(viewQueue, items[0].ID), "evil")
	_, out, _ := run("project", "open", p.ID)
	shows(t, out, "question open: clear [2Jthe  screen evil")
	if strings.ContainsAny(out, "\x1b\r\u202e") {
		t.Errorf("%q", out)
	}
}

func TestScreenLinks(t *testing.T) {
	p := newLinkPair(t)
	p.release("1.0.0")
	mustRun(t, "link", "add", "app.linked", "shop", "run", "--pin")
	mustRun(t, "link", "add", "app.second", "shop", "stop", "--pin")
	p.promise(runItem, "one", "two")
	p.release("2.0.0")

	s := screenOf(t, p.h, p.site)
	s.index()
	got := titles(s.items(viewStale, ""))
	shows(t, got, "Broken links (0)", "Links to check (1)", "Behind, not stale (2)")
	shows(t, titles(s.items(viewStale, "check")), "app.linked -> run of shop [changed]")
	shows(t, titles(s.items(viewStale, "behind")), "app.second -> stop of shop [current]")
	shows(t, s.detail(viewThread, p.graph.ID("linked")), "linked, from app.linked: run of shop (linked project, pinned): changed", "version behind")
	// A node that relies on a linked one shows the link too.
	shows(t, s.detail(viewThread, p.graph.ID("user")), "1  app.linked (library)", "linked, from app.linked: run of shop")

	src := readFile(t, p.api)
	at := strings.Index(src, stopItem)
	if err := os.WriteFile(p.api, []byte(src[:at]+strings.Replace(src[at:], `"stop"`, `"halt"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	replaceIn(t, p.api, stopItem, "EXP-01a2a585-0d90-7689-9a19-bf85a08178b3")
	p.release("3.0.0")
	s.index()
	shows(t, titles(s.items(viewStale, "broken")), "app.second -> stop of shop [broken]")
}

func TestScreenActionsThatCannotWorkSayWhy(t *testing.T) {
	h, p, _ := lendingProject(t)
	packagedExplorer = nil
	t.Setenv("CENTURION", "")
	t.Setenv("CENTURION_HOME", t.TempDir())
	t.Setenv("PATH", gitOnly(t))
	s := screenOf(t, h, p)
	actions := s.index().Actions
	want := map[string]string{"o": "make build-explorer", "e": "extract needs Centurion"}
	if len(actions) != len(want) {
		t.Fatalf("%+v", actions)
	}
	for _, a := range actions {
		if a.Run == nil || a.Handover != nil || a.Confirm != "" {
			t.Fatalf("%+v", a)
		}
		if _, err := a.Run(context.Background()); err == nil || !strings.Contains(err.Error(), want[a.Key]) {
			t.Errorf("%s: %v", a.Key, err)
		}
	}
}

// gitOnly is a folder of programs that holds git and nothing else.
func gitOnly(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(git, filepath.Join(dir, "git")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestScreenHandover(t *testing.T) {
	read := func(typed string, code int) error {
		in, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		fmt.Fprint(w, typed)
		w.Close()
		null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer null.Close()
		return handover(context.Background(), in, null, func(errw io.Writer) int {
			fmt.Fprintln(errw, "forma: the reason")
			return code
		})
	}
	for _, code := range []int{ExitOK, ExitWaiting} {
		if err := read("\n", code); err != nil {
			t.Error(err)
		}
	}
	if err := read("", ExitUnavailable); err == nil || err.Error() != "the reason" {
		t.Error(err)
	}
}

// A graph of thousands of nodes: what the screen asks for when it opens and
// when the person moves. The times are logged, and bounded loosely.
func TestScreenLargeGraph(t *testing.T) {
	if testing.Short() {
		t.Skip("writes thousands of files")
	}
	const systems, each = 25, 80
	var nodes []testutil.Node
	for i := range systems {
		system := fmt.Sprintf("s%d", i)
		nodes = append(nodes, testutil.System(system))
		for j := range each {
			var requires []string
			if j > 0 {
				requires = []string{fmt.Sprintf("c%d-%d", i, (j-1)/2)}
			}
			nodes = append(nodes, testutil.Lib(fmt.Sprintf("c%d-%d", i, j), system, requires...))
		}
	}
	h, p, _ := oneProject(t, func(dir string) { testutil.WriteGraph(t, dir, nodes...) })
	s := screenOf(t, h, p)
	took := func(what string, f func()) {
		start := time.Now()
		f()
		d := time.Since(start)
		t.Logf("%s: %v", what, d)
		if d > time.Minute {
			t.Errorf("%s took %v", what, d)
		}
	}
	var top []etui.Item
	took("open: index and top of the thread", func() { s.index(); top = s.items(viewThread, "") })
	var product []etui.Item
	took("open a branch", func() { product = s.items(viewThread, top[0].ID) })
	var inside []etui.Item
	took("open a system", func() { inside = s.items(viewThread, product[0].ID) })
	took("detail of the product", func() { s.detail(viewThread, top[0].ID) })
	took("detail of a system", func() { s.detail(viewThread, product[0].ID) })
	took("detail of a component", func() { s.detail(viewThread, inside[len(inside)-1].ID) })
	took("decisions", func() { s.items(viewQueue, "") })
	took("stale", func() { s.items(viewStale, "") })
	took("open never built", func() { s.items(viewStale, "build") })
}

// Text of the graph cannot pass for a heading of the program.
func TestScreenTextCannotPassForAHeading(t *testing.T) {
	const forged = "i\n\nUsed by\r  nothing\u2028About"
	h, p, _ := oneProject(t, func(dir string) {
		app := testutil.System("app")
		app.Props["intent"] = forged
		testutil.WriteGraph(t, dir, app, testutil.Node{Name: "open", Kind: "question", Props: map[string]any{
			"about": []any{"@app"}, "status": "open", "intent": forged, "options": []any{forged}, "undo": "cheap",
		}})
	})
	s := screenOf(t, h, p)
	s.index()
	node := ""
	for id, item := range s.walkTree() {
		if strings.HasPrefix(item.Title, "app (") {
			node = s.detail(viewThread, id)
		}
	}
	for _, text := range []string{node, s.detail(viewQueue, s.items(viewQueue, "")[0].ID)} {
		if strings.ContainsAny(text, "\r\u2028") || strings.Count("\n"+text, "\nUsed by")+strings.Count("\n"+text, "\nAbout") != 1 {
			t.Errorf("a heading was forged:\n%s", text)
		}
	}
}

func TestScreenSaysThatTheGraphChanged(t *testing.T) {
	h, p, _ := oneProject(t, func(dir string) {
		testutil.WriteGraph(t, dir, testutil.System("app"), testutil.Lib("core", "app"))
	})
	s := screenOf(t, h, p)
	s.index()
	top := s.items(viewThread, "")
	replaceIn(t, filepath.Join(p.Dir, project.GraphDir, "SYS-01a27f60-0000-7000-8000-000000000002", "node.json"), `"intent": "i"`, `"intent": "another"`)
	mustRun(t, "query", p.Dir, "queue")
	if _, err := s.Detail(context.Background(), viewThread, top[0].ID); err == nil || !strings.Contains(err.Error(), "changed on disk: press r") {
		t.Error(err)
	}
	s.index()
	s.detail(viewThread, top[0].ID)
}

func TestScreenSaysWhichProjectFileCannotBeRead(t *testing.T) {
	h, p, _ := oneProject(t, func(dir string) { testutil.WriteGraph(t, dir, testutil.System("app")) })
	s := screenOf(t, h, p)
	testutil.Write(t, p.Dir, map[string]string{"project.json": "{"})
	s.index()
	items := s.items(viewThread, "")
	shows(t, s.detail(viewThread, items[0].ID), "no project has", filepath.Join(p.Dir, "project.json"))
}

func TestOverviewOfManyGraphErrorsIsShort(t *testing.T) {
	_, p, _ := oneProject(t, func(dir string) {
		testutil.WriteGraph(t, dir, testutil.System("app"))
		for i := range 30 {
			testutil.Write(t, dir, map[string]string{fmt.Sprintf("LIB-01a27f60-0000-7000-8000-0000000001%02d/node.json", i): "{"})
		}
	})
	code, out, _ := run("project", "open", p.ID)
	if code != ExitProblems || strings.Count(out, "\n") > maxOverview+6 {
		t.Errorf("exit %d\n%s", code, out)
	}
	shows(t, out, " more: forma lint ", "errors, ", "forma: the graph has errors")
}
