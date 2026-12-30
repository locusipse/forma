package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/project"
)

// standInPlanar is the stand-in: this test binary under the name "planar".
func standInPlanar(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(realDir(t), "planar")
	if err := os.Symlink(self, program); err != nil {
		t.Fatal(err)
	}
	return program
}

// A withPlanar is a Forma home and a Planar home, with Planar installed or not.
type withPlanar struct {
	t       *testing.T
	h       project.Home
	program string
}

// newWithPlanar starts with Planar not installed.
func newWithPlanar(t *testing.T, program string) *withPlanar {
	t.Helper()
	h, _ := projectSetup(t)
	t.Setenv("PLANAR_HOME", realDir(t))
	t.Setenv("PLANAR_LEDGER", "")
	return &withPlanar{t, h, program}
}

func (w *withPlanar) install() { w.t.Setenv(project.PlanarVariable, w.program) }
func (w *withPlanar) remove()  { w.t.Setenv(project.PlanarVariable, "off") }

// planar runs the program itself, as a person would.
func (w *withPlanar) planar(args ...string) []byte {
	w.t.Helper()
	out, err := exec.Command(w.program, append(args, "--json")...).Output()
	if err != nil {
		w.t.Fatalf("planar %v: %v\n%s", args, err, out)
	}
	return out
}

func (w *withPlanar) registry() map[string]*standProject {
	w.t.Helper()
	var answer standRegistry
	if err := json.Unmarshal(w.planar("project", "list"), &answer); err != nil {
		w.t.Fatal(err)
	}
	out := map[string]*standProject{}
	for _, p := range answer.Projects {
		out[p.Name] = p
	}
	return out
}

// repositories is what Planar holds for a project: "name=path ..." by name.
func (w *withPlanar) repositories(name string) string {
	w.t.Helper()
	p := w.registry()[name]
	if p == nil {
		return "no project"
	}
	out := map[string]string{}
	for _, r := range p.Repositories {
		out[r.Name] = r.Path
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func want(pairs ...string) string {
	out := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = pairs[i+1]
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// quiet runs a command that succeeds and says nothing on the error stream.
func quiet(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errw := run(args...)
	if code != ExitOK || strings.Contains(errw, "planar") {
		t.Fatalf("%v: exit %d\n%s%s", args, code, out, errw)
	}
	return out
}

func committedRepo(t *testing.T, name string) string {
	t.Helper()
	dir := codeRepo(t, name)
	gitOut(t, dir, "commit", "--quiet", "--allow-empty", "-m", "start "+name)
	return dir
}

func commitCount(t *testing.T, p project.Project) string {
	return gitOut(t, p.Dir, "rev-list", "--count", "HEAD")
}

func move(t *testing.T, from, to string) string {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	return to
}

func TestPlanarStandIn(t *testing.T) {
	planarCases(t, standInPlanar(t))
}

// TestPlanarProgram runs the same cases against a real planar, named by
// FORMA_TEST_PLANAR.
func TestPlanarProgram(t *testing.T) {
	program := os.Getenv("FORMA_TEST_PLANAR")
	if program == "" {
		t.Skip("set FORMA_TEST_PLANAR to a planar program that has the registry")
	}
	planarCases(t, program)
	t.Run("a repository that Planar finds moved", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		repo := committedRepo(t, "engine")
		quiet(t, "project", "new")
		moved := move(t, repo, repo+"-moved")
		t.Chdir(moved)
		quiet(t, ".", "--no-open")
		if got := listed(t, w.h)[0].Repositories[0].Path; got != moved {
			t.Errorf("Forma has %s, not %s", got, moved)
		}
	})
}

func planarCases(t *testing.T, program string) {
	t.Run("installed later", func(t *testing.T) {
		w := newWithPlanar(t, program)
		engine := committedRepo(t, "engine")
		quiet(t, "project", "new", "--name", "shop")
		web := committedRepo(t, "web")
		quiet(t, "project", "add", "shop")
		shop := listed(t, w.h)[0]
		before := commitCount(t, shop)

		w.install()
		quiet(t, "project", "list")
		if got := w.repositories("shop"); got != want("engine", engine, "web", web) {
			t.Fatalf("handed over %s", got)
		}
		if p := w.registry()["shop"]; p.ID != shop.ID || p.Folder != shop.Dir {
			t.Errorf("%+v", p)
		}
		if after := commitCount(t, shop); after != before {
			t.Errorf("the project folder gained a commit: %s, then %s", before, after)
		}
		if found, _ := exec.Command("grep", "-ril", "planar", shop.Dir).Output(); len(found) > 0 {
			t.Errorf("the project folder names Planar: %s", found)
		}

		// A repository that only Planar has for the project is not in it.
		stray := committedRepo(t, "stray")
		w.planar("project", "repo", "set", shop.ID, "stray", stray)
		if code, out, _ := run("link", "list"); code == ExitOK {
			t.Errorf("taken for the project's: %q", out)
		}
		if got := w.repositories("shop"); got != want("engine", engine, "web", web) {
			t.Errorf("the stray repository is kept: %s", got)
		}

		// Forgotten there, it stays so until Forma changes it.
		w.planar("project", "forget", shop.ID)
		quiet(t, "project", "list")
		if got := w.repositories("shop"); got != "no project" {
			t.Fatalf("told again: %s", got)
		}
		t.Chdir(web)
		quiet(t, "project", "add", "shop")
		if got := w.repositories("shop"); got != want("engine", engine, "web", web) {
			t.Fatalf("added again: %s", got)
		}
		w.planar("project", "forget", shop.ID)
		tool := committedRepo(t, "tool")
		quiet(t, "project", "add", "shop")
		if got := w.repositories("shop"); got != want("engine", engine, "tool", tool, "web", web) {
			t.Errorf("after a change: %s", got)
		}
	})

	t.Run("told and asked", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		engine := committedRepo(t, "engine")
		quiet(t, "project", "new", "--name", "shop")
		web := committedRepo(t, "web")
		quiet(t, "project", "add", "shop")
		if got := w.repositories("shop"); got != want("engine", engine, "web", web) {
			t.Fatalf("told %s", got)
		}
		deep := filepath.Join(engine, "a", "b", "c")
		if err := os.MkdirAll(deep, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(deep)
		if out := quiet(t, ".", "--no-open"); !strings.HasPrefix(out, "Project ") {
			t.Errorf("forma .: %q", out)
		}
		committedRepo(t, "nobody")
		code, out, errw := run(".", "--no-open")
		if code != ExitProblems || out != "" || !strings.HasPrefix(errw, "forma: no project claims this repository, and standard input") {
			t.Errorf("unclaimed: exit %d %q %q", code, out, errw)
		}
	})

	t.Run("a repository nested in a known one", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		outer := committedRepo(t, "outer")
		quiet(t, "project", "new")
		const url = "https://example.invalid/inner.git"
		first := committedRepo(t, "inner")
		gitOut(t, first, "remote", "add", "origin", url)
		quiet(t, "project", "new")
		source := committedRepo(t, "lib")
		gitOut(t, outer, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", source, "sub")
		nested := filepath.Join(outer, "vendor", "new")
		gitOut(t, realDir(t), "init", "--quiet", nested)

		for _, dir := range []string{nested, filepath.Join(outer, "sub")} {
			t.Chdir(dir)
			for _, args := range [][]string{{".", "--no-open"}, {"link", "list"}} {
				code, out, errw := run(args...)
				if code != ExitProblems || out != "" || !strings.HasPrefix(errw, "forma: no project claims this ") {
					t.Errorf("%s %v: exit %d %q %q", dir, args, code, out, errw)
				}
			}
		}

		// One that another project names by its remote is that project's.
		if err := os.RemoveAll(first); err != nil {
			t.Fatal(err)
		}
		clone := filepath.Join(outer, "vendor", "inner")
		gitOut(t, realDir(t), "init", "--quiet", clone)
		gitOut(t, clone, "remote", "add", "origin", url)
		t.Chdir(clone)
		quiet(t, ".", "--no-open")
		for _, p := range listed(t, w.h) {
			if p.Name == "inner" && p.Repositories[0].Path != clone {
				t.Errorf("inner is at %q", p.Repositories[0].Path)
			}
		}
		if got := w.repositories("inner"); got != want("inner", clone) {
			t.Errorf("Planar holds %s", got)
		}
	})

	t.Run("two folders of one project", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		committedRepo(t, "engine")
		quiet(t, "project", "new", "--name", "shop")
		shop := listed(t, w.h)[0]

		home := filepath.Join(realDir(t), "copy")
		if err := os.CopyFS(home, os.DirFS(w.h.Dir)); err != nil {
			t.Fatal(err)
		}
		t.Setenv(project.HomeVariable, home)
		code, out, errw := run("project", "list")
		if code != ExitOK || !strings.Contains(out, shop.Dir) || strings.Count(errw, "\n") != 1 ||
			!strings.Contains(errw, "has two folders: using "+shop.Dir+", which Planar holds, not "+filepath.Join(home, "projects", "shop")) {
			t.Errorf("exit %d %q %q", code, out, errw)
		}
	})

	t.Run("a name that does not print", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		taken := committedRepo(t, "taken")
		w.planar("project", "tell", "elsewhere-1", "--folder", realDir(t), "--name", "a\x1b[31m\nforma: ok", "--repo", "x="+taken)
		code, _, errw := run("project", "new")
		if code != ExitProblems || strings.Contains(errw, "\x1b") || strings.Count(errw, "\n") != 1 ||
			!strings.Contains(errw, `"a\x1b[31m\nforma: ok"`) {
			t.Errorf("exit %d %q", code, errw)
		}
	})

	t.Run("a repository another project holds", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		taken := committedRepo(t, "taken")
		w.planar("project", "tell", "elsewhere-1", "--folder", realDir(t), "--name", "elsewhere", "--repo", "x="+taken)
		for _, args := range [][]string{{"project", "new"}, {".", "--no-open"}} {
			code, _, errw := run(args...)
			if code != ExitProblems || !strings.Contains(errw, "already belongs to project elsewhere (elsewhere-1)") {
				t.Errorf("%v: exit %d %q", args, code, errw)
			}
		}
		if got := listed(t, w.h); len(got) != 0 {
			t.Fatalf("made %+v", got)
		}
		engine := committedRepo(t, "engine")
		quiet(t, "project", "new", "--name", "shop")
		shop := listed(t, w.h)[0]
		before := commitCount(t, shop)
		code, _, errw := run("project", "add", "shop", taken)
		if code != ExitProblems || !strings.Contains(errw, "already belongs to project elsewhere") {
			t.Errorf("add: exit %d %q", code, errw)
		}
		if got := listed(t, w.h)[0]; len(got.Repositories) != 1 || commitCount(t, shop) != before {
			t.Errorf("something was written: %+v", got)
		}
		if got := w.repositories("shop"); got != want("engine", engine) {
			t.Errorf("Planar holds %s", got)
		}

		// Held when Forma hands over what it has: said, and the rest told.
		w.remove()
		other := committedRepo(t, "other")
		mine := committedRepo(t, "mine")
		quiet(t, "project", "new", "--name", "site")
		quiet(t, "project", "add", "site", other)
		w.planar("project", "repo", "set", "elsewhere-1", "y", other)
		w.install()
		code, _, errw = run("project", "list")
		if code != ExitOK || strings.Count(errw, "\n") != 1 || !strings.Contains(errw, "the repository other of project site is not recorded there") {
			t.Fatalf("handover: exit %d %q", code, errw)
		}
		if got := w.repositories("site"); got != want("mine", mine) {
			t.Errorf("Planar holds %s", got)
		}
		quiet(t, "project", "list") // said once
	})

	t.Run("moved", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		engine := committedRepo(t, "engine")
		quiet(t, "project", "new", "--name", "shop")
		id := listed(t, w.h)[0].ID
		t.Chdir(realDir(t))
		path := func() string { return listed(t, w.h)[0].Repositories[0].Path }

		// Planar says it moved.
		second := move(t, engine, engine+"-2")
		w.planar("project", "repo", "set", id, "engine", second)
		quiet(t, "project", "list")
		if got := path(); got != second {
			t.Fatalf("Planar corrected it, and Forma has %q", got)
		}

		// Planar is removed, Forma is told of a move, and Planar is back.
		w.remove()
		third := move(t, second, engine+"-3")
		quiet(t, "project", "add", "--as", "engine", "shop", third)
		w.install()
		quiet(t, "project", "list")
		if got := w.repositories("shop"); path() != third || got != want("engine", third) {
			t.Fatalf("Forma corrected it: it has %q, Planar %s", path(), got)
		}

		// And when Planar is there.
		fourth := move(t, third, engine+"-4")
		quiet(t, "project", "add", "--as", "engine", "shop", fourth)
		if got := w.repositories("shop"); got != want("engine", fourth) {
			t.Fatalf("told %s", got)
		}
	})

	t.Run("another home", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		engine := committedRepo(t, "engine")
		quiet(t, "project", "new", "--name", "shop")
		shop := listed(t, w.h)[0]

		t.Setenv("PLANAR_HOME", realDir(t))
		quiet(t, "project", "list")
		if got := w.repositories("shop"); got != want("engine", engine) {
			t.Fatalf("a new Planar home was handed %s", got)
		}

		t.Setenv(project.HomeVariable, filepath.Join(realDir(t), "home"))
		out := quiet(t, "project", "list")
		if !strings.Contains(out, shop.Dir) || !strings.Contains(out, "repository engine: "+engine) {
			t.Errorf("another Forma home lists %q", out)
		}
		t.Chdir(engine)
		quiet(t, ".", "--no-open")
	})

	t.Run("a project folder moved", func(t *testing.T) {
		w := newWithPlanar(t, program)
		w.install()
		engine := committedRepo(t, "engine")
		quiet(t, "project", "new", "--name", "shop")
		shop := listed(t, w.h)[0]
		folder := move(t, shop.Dir, filepath.Join(realDir(t), "elsewhere"))
		w.planar("project", "update", shop.ID, "--folder", folder)

		if got := listed(t, w.h.WithPlanar(os.Stderr)); len(got) != 1 || got[0].Dir != folder {
			t.Fatalf("%+v", got)
		}
		t.Chdir(filepath.Join(folder, "graph"))
		quiet(t, ".", "--no-open")
		t.Chdir(engine)
		quiet(t, ".", "--no-open")
		web := committedRepo(t, "web")
		quiet(t, "project", "add", "shop")
		if got := w.repositories("shop"); got != want("engine", engine, "web", web) {
			t.Errorf("told %s", got)
		}
		if w.registry()["shop"].Folder != folder || gitOut(t, folder, "rev-list", "--count", "HEAD") != "2" {
			t.Error("the repository was not added where the folder is")
		}
		code, _, errw := run("project", "add", "shop", folder)
		if code == ExitOK || !strings.Contains(errw, "is in the project folder") {
			t.Errorf("the folder as a repository: exit %d %q", code, errw)
		}
	})

	t.Run("links", func(t *testing.T) {
		p := newLinkPair(t)
		t.Setenv("PLANAR_HOME", realDir(t))
		w := &withPlanar{t, p.h, program}
		w.install()
		needs := func() standNeed {
			t.Helper()
			site := w.registry()["site"]
			if site == nil || len(site.Requires) != 1 || site.Requires[0].Project != p.shop.ID || site.Requires[0].Behind == nil {
				t.Fatalf("Planar holds %+v", site)
			}
			return site.Requires[0]
		}
		quiet(t, "link", "add", "--pin", "app.linked", "shop", "run")
		if n := needs(); *n.Behind != 0 || !n.Resolves {
			t.Errorf("added: %d %v", *n.Behind, n.Resolves)
		}
		quiet(t, "link", "add", "app.second", "shop", "stop")
		p.promise(stopItem, "one", "two")
		p.release("0.2.0")
		quiet(t, "link", "check")
		if n := needs(); *n.Behind != 1 || !n.Resolves { // the most of the two links
			t.Errorf("checked: %d %v", *n.Behind, n.Resolves)
		}
		replaceIn(t, p.api, `"`+stopItem+`"`, `"EXP-01900000-0000-7000-8000-0000000000ff"`)
		p.release("0.3.0")
		if code, _, errw := run("link", "check"); code != ExitProblems || strings.Contains(errw, "planar") {
			t.Fatalf("broken: exit %d %q", code, errw)
		}
		if n := needs(); n.Resolves {
			t.Error("a broken link resolves")
		}
	})
}

func TestPlanarFails(t *testing.T) {
	program := standInPlanar(t)
	old := project.PlanarTimeout
	t.Cleanup(func() { project.PlanarTimeout = old })
	for _, c := range []struct{ name, setting, mode, says string }{
		{"too old", program, "old", "has no registry of projects"},
		{"broken", program, "garbage", "does not know"},
		{"another program", program, "empty", "does not know"},
		{"slow", program, "slow", "did not answer within"},
		{"failing", program, "busy", "failed: Database"},
		{"missing", "/no/such/planar", "", "failed:"},
		{"relative", "bin/planar", "", "must be an absolute path or off"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWithPlanar(t, program)
			project.PlanarTimeout = 10 * time.Second
			if c.mode == "slow" {
				project.PlanarTimeout = 500 * time.Millisecond
			}
			t.Setenv(project.PlanarVariable, c.setting)
			t.Setenv("STANDIN_PLANAR", c.mode)
			engine := codeRepo(t, "engine")
			said := func(args ...string) string {
				t.Helper()
				code, out, errw := run(args...)
				if code != ExitOK || strings.Count(errw, "forma: planar: ") != 1 || strings.Count(errw, "\n") != 1 || !strings.Contains(errw, c.says) {
					t.Fatalf("%v: exit %d %q %q", args, code, out, errw)
				}
				return out
			}
			if out := said("project", "new"); !strings.Contains(out, "repository engine: "+engine) {
				t.Errorf("new: %q", out)
			}
			said("project", "list")
			web := codeRepo(t, "web")
			said("project", "add", "engine", web)
			code, out, errw := run(".", "--no-open")
			if code != ExitOK || !strings.Contains(errw, c.says) || !strings.Contains(out, "Project engine\n") {
				t.Errorf("forma .: exit %d %q %q", code, out, errw)
			}
			if _, err := os.Stat(filepath.Join(w.h.Dir, "planar.json")); err == nil {
				t.Error("planar.json was written")
			}
		})
	}
}

// A project new that is killed once Planar was told leaves no claim behind.
func TestPlanarKilled(t *testing.T) {
	w := newWithPlanar(t, standInPlanar(t))
	w.install()
	engine := committedRepo(t, "engine")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "project", "new", "--name", "lost")
	cmd.Env = append(os.Environ(), asForma+"=1")
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.Exited() {
		t.Fatalf("not killed: %v %s", err, out)
	}
	if w.registry()["lost"] == nil {
		t.Fatal("Planar was not told")
	}
	quiet(t, "project", "new", "--name", "shop")
	if w.registry()["lost"] != nil || w.repositories("shop") != want("engine", engine) {
		t.Errorf("Planar holds %s", w.planar("project", "list"))
	}
	if _, err := os.Stat(filepath.Join(w.h.Dir, "planar-pending.json")); err == nil {
		t.Error("the pending claim is kept")
	}
}

// The record of a killed creation is about its own project only: not about
// another made in the same folder since, nor about one that was made and moved.
func TestPlanarPending(t *testing.T) {
	w := newWithPlanar(t, standInPlanar(t))
	w.install()
	engine := committedRepo(t, "engine")
	pending := filepath.Join(w.h.Dir, "planar-pending.json")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "project", "new", "--name", "shop")
	cmd.Env = append(os.Environ(), asForma+"=1")
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.Exited() {
		t.Fatalf("not killed: %v %s", err, out)
	}
	record, err := os.ReadFile(pending)
	if err != nil {
		t.Fatal(err)
	}
	program := os.Getenv(project.PlanarVariable)
	t.Setenv(project.PlanarVariable, "off")
	quiet(t, "project", "new", "--name", "shop")
	t.Setenv(project.PlanarVariable, program)
	quiet(t, "project", "list")
	held := string(w.planar("project", "list"))
	if strings.Count(held, `"folder"`) != 1 || w.repositories("shop") != want("engine", engine) {
		t.Errorf("Planar holds %s", held)
	}

	// The record outlives the creation, and the project's folder moves.
	var c map[string]any
	if err := json.Unmarshal(record, &c); err != nil {
		t.Fatal(err)
	}
	made := w.registry()["shop"]
	c["id"] = made.ID
	src, _ := json.Marshal(c)
	if err := os.WriteFile(pending, src, 0o600); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(realDir(t), "moved")
	if err := os.Rename(made.Folder, moved); err != nil {
		t.Fatal(err)
	}
	w.planar("project", "update", made.ID, "--folder", moved)
	quiet(t, "project", "list")
	if now := w.registry()["shop"]; now == nil || now.Folder != moved {
		t.Errorf("the project was forgotten: %s", w.planar("project", "list"))
	}
}

// Without a Planar, and with one turned off, Forma says and keeps what it did
// before; unset, the one on PATH is used.
func TestPlanarFound(t *testing.T) {
	program := standInPlanar(t)
	gitProgram, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	tools := realDir(t)
	if err := os.Symlink(gitProgram, filepath.Join(tools, "git")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, path string
		set        bool
		setting    string
		used       bool
	}{
		{"none on PATH", tools, false, "", false},
		{"empty", filepath.Dir(program) + ":" + tools, true, "", false},
		{"off", filepath.Dir(program) + ":" + tools, true, "off", false},
		{"on PATH", filepath.Dir(program) + ":" + tools, false, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWithPlanar(t, program)
			t.Setenv("PATH", c.path)
			t.Setenv(project.PlanarVariable, c.setting)
			if !c.set {
				os.Unsetenv(project.PlanarVariable)
			}
			codeRepo(t, "engine")
			quiet(t, "project", "new")
			quiet(t, "project", "list")
			_, calls := os.Stat(filepath.Join(os.Getenv("PLANAR_HOME"), "calls.log"))
			_, state := os.Stat(filepath.Join(w.h.Dir, "planar.json"))
			if (calls == nil) != c.used || (state == nil) != c.used {
				t.Errorf("Planar was used: %v %v", calls == nil, state == nil)
			}
		})
	}
}

// Whatever a test sets Planar to, its home is not the person's.
func TestNoTestMeetsThePersonsPlanarHome(t *testing.T) {
	home := os.Getenv("PLANAR_HOME")
	if !strings.HasPrefix(home, resolveExisting(os.TempDir())+string(filepath.Separator)) {
		t.Errorf("PLANAR_HOME is %q", home)
	}
}
