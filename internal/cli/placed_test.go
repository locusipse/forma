package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/testutil"
)

// A placedProject is a project of two repositories, engine and web, with the
// nodes alpha and beta placed in each by the places given.
type placedProject struct {
	folder, engine, web string
	graph               testutil.Graph
}

func newPlacedProject(t *testing.T) *placedProject {
	t.Helper()
	h, _ := projectSetup(t)
	engine := codeRepo(t, "engine")
	mustRun(t, "project", "new", "--name", "shop")
	web := codeRepo(t, "web")
	mustRun(t, "project", "add", "shop")
	p := &placedProject{folder: listed(t, h)[0].Dir, engine: engine, web: web}
	if err := os.RemoveAll(filepath.Join(p.folder, "graph")); err != nil {
		t.Fatal(err)
	}
	p.graph = testutil.WriteGraph(t, filepath.Join(p.folder, "graph"), testutil.Lib("alpha", ""), testutil.Lib("beta", ""))
	for _, dir := range []string{engine, web} {
		testutil.Write(t, dir, map[string]string{
			"go.mod":         "module example.test/p\n\ngo 1.22\n",
			"alpha/alpha.go": "package alpha\n\nimport \"example.test/p/beta\"\n\nvar _ = beta.B\n",
			"beta/beta.go":   "package beta\n\nvar B = 1\n",
		})
	}
	return p
}

func (p *placedProject) place(t *testing.T, places ...string) {
	t.Helper()
	var list []string
	for _, place := range places {
		f := strings.Fields(place) // node, repository, path
		repo := ""
		if f[1] != "-" {
			repo = `"repository":"` + f[1] + `",`
		}
		list = append(list, `{"node":"`+p.graph.ID(f[0])+`",`+repo+`"path":"`+f[2]+`","language":"go"}`)
	}
	testutil.Write(t, p.folder, map[string]string{"graph/placement.json": `{"forma":"placement","version":1,"places":[` + strings.Join(list, ",") + `]}`})
}

func TestCheckAcrossRepositories(t *testing.T) {
	p := newPlacedProject(t)
	// A node is placed once, and the same path may be in two repositories.
	p.place(t, "alpha engine alpha/", "beta engine beta/")
	code, out, errw := run("check", p.folder)
	want := "engine: alpha/alpha.go:3:8: error: alpha imports beta without a requires path [undeclared-import]\n1 finding in 2 files\n"
	if code != ExitProblems || out != want {
		t.Errorf("exit %d\n%s%s", code, out, errw)
	}

	p.place(t, "alpha engine alpha/", "beta web alpha/")
	code, out, errw = run("check", p.folder)
	if code != ExitOK || out != "0 findings in 4 files\n" {
		t.Errorf("an import between two repositories: exit %d\n%s%s", code, out, errw)
	}

	if err := os.RemoveAll(p.web); err != nil {
		t.Fatal(err)
	}
	code, out, errw = run("check", p.folder)
	if code != ExitProblems || !strings.Contains(out, "web: not checked: the repository is not on this machine: forma project add --as web shop <dir>") ||
		!strings.HasSuffix(out, "0 findings in 2 files; not checked: web\n") {
		t.Errorf("a repository that is not here: exit %d\n%s%s", code, out, errw)
	}
	code, out, errw = run("check", p.folder, "--json")
	var got struct {
		Problems, Findings []structureItem
		Repositories       []checkedRepository
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != ExitProblems {
		t.Fatalf("exit %d %v\n%s%s", code, err, out, errw)
	}
	if len(got.Repositories) != 2 || !got.Repositories[0].Checked || got.Repositories[1].Checked || got.Repositories[1].Reason == "" {
		t.Errorf("repositories %+v", got.Repositories)
	}
}

func TestCheckPlacementOfAProjectFolder(t *testing.T) {
	p := newPlacedProject(t)
	for _, c := range []struct{ place, code, say string }{
		{"alpha - alpha/", "bad-value", "places[0].repository: a place needs repository"},
		{"alpha other alpha/", "unknown-repository", `places[0].repository: "other" is no repository of the project (it has engine, web)`},
		{"alpha engine ../alpha", "bad-path", "relative to the repository's folder"},
	} {
		p.place(t, c.place)
		for _, args := range [][]string{{"check", p.folder}, {"lint", p.folder}, {"lint", filepath.Join(p.folder, "graph")}} {
			code, out, errw := run(args...)
			if code != ExitProblems || !strings.Contains(out, c.say) || !strings.Contains(out, "["+c.code+"]") {
				t.Errorf("%v of %q: exit %d\n%s%s", args, c.place, code, out, errw)
			}
		}
	}
	p.place(t, "alpha engine alpha/")
	if code, _, errw := run("check", p.folder, "--code", p.folder); code != ExitUsage || !strings.Contains(errw, "--code is not taken") {
		t.Errorf("--code: exit %d %s", code, errw)
	}
	if code, _, errw := run("view", p.folder); code != ExitOK {
		t.Errorf("view: exit %d %s", code, errw)
	}
}

// Beside its code a graph takes no repository in a place, whatever another
// program's project.json there says.
func TestCheckBesideCodeRefusesARepository(t *testing.T) {
	projectSetup(t)
	dir := structureProject(t)
	testutil.Write(t, dir, map[string]string{"project.json": `{"name": "another program's"}`})
	replaceIn(t, filepath.Join(dir, "graph", "placement.json"), `"path"`, `"repository": "engine", "path"`)
	code, out, errw := run("check", dir)
	if code != ExitProblems || !strings.Contains(out, "places[0].repository: is not a key of a place [unknown-property]") {
		t.Errorf("exit %d\n%s%s", code, out, errw)
	}
}

func TestProjectVersionOfAShallowFolder(t *testing.T) {
	p := newLinkPair(t)
	p.release("1.0.0")
	p.promise(runItem, "one", "two")
	commitAll(t, p.shop)
	clone := func(depth string) {
		to := filepath.Join(realDir(t), "clone")
		gitOut(t, p.shop.Dir, "clone", "--quiet", "--depth", depth, "file://"+p.shop.Dir, to)
		if err := os.RemoveAll(p.shop.Dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(to, p.shop.Dir); err != nil {
			t.Fatal(err)
		}
	}
	// The history still holds the commit before the one that set the version.
	clone("3")
	if out := mustRun(t, "project", "version", "shop"); !strings.Contains(out, "proposed: 2.0.0") {
		t.Errorf("a deep enough history: %s", out)
	}
	clone("1")
	code, out, errw := run("project", "version", "shop")
	if code != ExitProblems || !strings.Contains(out, "the commit that set version 1.0.0 is not in the history") ||
		strings.Contains(out, "proposed:") || strings.Contains(out, "exposed items") {
		t.Errorf("exit %d\n%s%s", code, out, errw)
	}
}

func TestLinkAddSharedName(t *testing.T) {
	p := newLinkPair(t)
	jobs := testutil.Lib("jobs", "api")
	jobs.ID = "LIB-01a27f70-0000-7000-8000-000000000001"
	jobs.Props["exposes"] = []any{map[string]any{"names": []any{"run"}, "promise": "p"}}
	graph := filepath.Join(p.shop.Dir, "graph")
	api := filepath.Base(filepath.Dir(p.api))
	node := testutil.WriteGraph(t, t.TempDir(), testutil.System("api"), jobs)
	manifest := strings.ReplaceAll(readFile(t, filepath.Join(node.Dir, jobs.ID, "node.json")), node.ID("api"), api)
	testutil.Write(t, graph, map[string]string{jobs.ID + "/node.json": manifest})
	commitAll(t, project.Project{Dir: p.shop.Dir})

	code, _, errw := run("link", "add", "app.linked", "shop", "run")
	for _, say := range []string{
		`2 exposed items have the name "run": give the ID`,
		"\n  api: " + runItem,
		"\n  api.jobs: no ID; mint one with forma id --expose run " + graph + " api.jobs",
		"commit a minted ID there",
	} {
		if !strings.Contains(errw, say) {
			t.Errorf("exit %d, no %q in %q", code, say, errw)
		}
	}
	mustRun(t, "id", "--expose", "run", graph, "api.jobs")
}
