package cli

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/testutil"
)

// realDir is a temporary folder with its links resolved.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// A viewerStub records what would have been opened in a browser.
type viewerStub struct {
	opened []string // the addresses
	pages  []string // what each served
}

// projectSetup gives a test its own home and git settings, a packaged viewer,
// free ports, a short idle exit and a browser that is not one.
func projectSetup(t *testing.T) (project.Home, *viewerStub) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	for _, v := range os.Environ() {
		if name, value, _ := strings.Cut(v, "="); strings.HasPrefix(name, "GIT_") {
			t.Setenv(name, value) // restored after the test
			os.Unsetenv(name)
		}
	}
	user := realDir(t)
	// No maintenance: git would start it behind a test that then removes the folder.
	config := "[user]\n\tname = Person\n\temail = person@example.com\n[maintenance]\n\tauto = false\n[gc]\n\tauto = 0\n"
	if err := os.WriteFile(filepath.Join(user, ".gitconfig"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", user)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("XDG_CONFIG_HOME", realDir(t))
	t.Setenv("CTRN_CONTROL", "")
	t.Setenv(project.PlanarVariable, "off")
	home := filepath.Join(realDir(t), "home")
	t.Setenv(project.HomeVariable, home)

	oldViewer, oldIdle, oldPort, oldOpen := packagedExplorer, viewerIdle, viewerPort, openBrowser
	oldTerminal, oldStdin := isTerminal, stdin
	t.Cleanup(func() {
		packagedExplorer, viewerIdle, viewerPort, openBrowser = oldViewer, oldIdle, oldPort, oldOpen
		isTerminal, stdin = oldTerminal, oldStdin
	})
	stub := &viewerStub{}
	packagedExplorer = fstest.MapFS{"index.html": {Data: []byte("viewer")}}
	viewerIdle, viewerPort = 500*time.Millisecond, 0
	openBrowser = func(url string) error {
		stub.opened = append(stub.opened, url)
		client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		res, err := client.Get(url)
		if err != nil {
			t.Error(err)
			return nil
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		stub.pages = append(stub.pages, string(body))
		return nil
	}
	isTerminal = func() bool { return false }
	return project.Home{Dir: home}, stub
}

// codeRepo makes a repository in a folder called name and moves into it.
func codeRepo(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(realDir(t), name)
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Chdir(dir)
	return dir
}

func listed(t *testing.T, h project.Home) []project.Project {
	t.Helper()
	projects, problems, err := h.List()
	if err != nil || len(problems) > 0 {
		t.Fatal(problems, err)
	}
	return projects
}

// untouched fails when a command made Forma's home.
func untouched(t *testing.T, h project.Home) {
	t.Helper()
	if _, err := os.Stat(h.Dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the home was made: %v", err)
	}
}

func TestProjectNew(t *testing.T) {
	h, _ := projectSetup(t)
	repo := codeRepo(t, "engine")
	code, out, errw := run("project", "new", "--name", "shop", "--as", "core")
	if code != ExitOK || !strings.Contains(out, "started project shop (PRJ-") || !strings.Contains(out, "repository core: "+repo) {
		t.Fatalf("exit %d %q %q", code, out, errw)
	}
	if got := listed(t, h); len(got) != 1 || got[0].Name != "shop" {
		t.Fatalf("%+v", got)
	}
	if entries, err := os.ReadDir(repo); err != nil || len(entries) != 1 {
		t.Errorf("the repository changed: %v %v", entries, err)
	}
	code, _, errw = run("project", "new", "--name", "other", repo)
	if code != ExitProblems || !strings.Contains(errw, "already belongs to project shop") {
		t.Errorf("held: exit %d %q", code, errw)
	}
	t.Chdir(realDir(t))
	code, _, errw = run("project", "new")
	if code != ExitProblems || !strings.Contains(errw, "needs a git repository") {
		t.Errorf("no repository: exit %d %q", code, errw)
	}
	codeRepo(t, "bad name")
	code, _, errw = run("project", "new")
	if code != ExitUsage || !strings.Contains(errw, "--name") {
		t.Errorf("bad name: exit %d %q", code, errw)
	}
}

func TestProjectAdd(t *testing.T) {
	h, _ := projectSetup(t)
	first := codeRepo(t, "engine")
	if code, _, errw := run("project", "new"); code != ExitOK {
		t.Fatal(errw)
	}
	second := codeRepo(t, "web")
	code, out, errw := run("project", "add", "engine")
	if code != ExitOK || !strings.Contains(out, "added repository web to project engine") {
		t.Fatalf("exit %d %q %q", code, out, errw)
	}
	code, out, _ = run("project", "add", listed(t, h)[0].ID, second)
	if code != ExitOK || !strings.Contains(out, "already has this repository as web: nothing changed") {
		t.Errorf("again: exit %d %q", code, out)
	}
	// The second repository moves: adding it under its name records the path.
	moved := second + "-moved"
	t.Chdir(first)
	if err := os.Rename(second, moved); err != nil {
		t.Fatal(err)
	}
	code, out, errw = run("project", "add", "--as", "web", "engine", moved)
	if code != ExitOK || !strings.Contains(out, "recorded where repository web") {
		t.Errorf("bind: exit %d %q %q", code, out, errw)
	}
	other := codeRepo(t, "other")
	if code, _, errw := run("project", "new"); code != ExitOK {
		t.Fatal(errw)
	}
	code, _, errw = run("project", "add", "other", first)
	if code != ExitProblems || !strings.Contains(errw, "already belongs to project engine") {
		t.Errorf("held: exit %d %q", code, errw)
	}
	if code, _, errw := run("project", "add", "missing", other); code != ExitUsage || !strings.Contains(errw, "no project") {
		t.Errorf("missing: exit %d %q", code, errw)
	}
	if code, _, _ := run("project", "add"); code != ExitUsage {
		t.Errorf("no project given: exit %d", code)
	}
}

func TestProjectList(t *testing.T) {
	h, _ := projectSetup(t)
	code, out, _ := run("project", "list")
	if code != ExitOK || !strings.Contains(out, "no projects") {
		t.Fatalf("empty: exit %d %q", code, out)
	}
	if code, out, _ := run("project", "list", "--json"); code != ExitOK || strings.TrimSpace(out) != "[]" {
		t.Errorf("empty JSON: exit %d %q", code, out)
	}
	untouched(t, h)
	repo := codeRepo(t, "engine")
	if code, _, errw := run("project", "new"); code != ExitOK {
		t.Fatal(errw)
	}
	code, out, errw := run("project", "list")
	p := listed(t, h)[0]
	for _, want := range []string{"engine  " + p.ID, "folder: " + p.Dir, "repository engine: " + repo} {
		if code != ExitOK || !strings.Contains(out, want) {
			t.Errorf("exit %d, no %q in %q %q", code, want, out, errw)
		}
	}
	if err := os.MkdirAll(filepath.Join(h.Dir, "projects", "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, errw = run("project", "list", "--json")
	var got []project.Project
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err, out)
	}
	if code != ExitProblems || len(got) != 1 || got[0].ID != p.ID || !strings.Contains(errw, "broken") {
		t.Errorf("broken: exit %d %+v %q", code, got, errw)
	}
}

func TestProjectCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"project"}, {"project", "nope"}, {"project", "open"}, {"project", "list", "x"}, {".", "x"}, {"explorer", "a", "b"}} {
		if code, _, errw := run(args...); code != ExitUsage || !strings.Contains(errw, "Usage") {
			t.Errorf("%v: exit %d %q", args, code, errw)
		}
	}
	if code, out, _ := run("project", "--help"); code != ExitOK || !strings.Contains(out, "forma project open") {
		t.Errorf("help: exit %d %q", code, out)
	}
}

func TestViewerCommandsServeAndOpen(t *testing.T) {
	_, stub := projectSetup(t)
	codeRepo(t, "engine")
	if code, _, errw := run("project", "new"); code != ExitOK {
		t.Fatal(errw)
	}
	h := project.Home{Dir: os.Getenv(project.HomeVariable)}
	folder := listed(t, h)[0].Dir
	code, out, errw := run("explorer", folder)
	if code != ExitOK || len(stub.opened) != 1 || !strings.Contains(out, "serving at "+stub.opened[0]) {
		t.Fatalf("exit %d opened %v %q %q", code, stub.opened, out, errw)
	}
	if !strings.HasPrefix(stub.opened[0], "http://127.0.0.1:") || len(stub.pages) != 1 || stub.pages[0] != "viewer" {
		t.Errorf("%v served %q", stub.opened, stub.pages)
	}
	// Without a terminal the commands of the screen serve nothing and open no
	// browser, whatever flags the viewer is given.
	stub.opened = nil
	for _, args := range [][]string{{"."}, {"project", "open", "engine"}, {"project", "open", "--no-open", "engine"}, {".", "--port", "0"}} {
		code, out, errw := run(args...)
		if code != ExitOK || len(stub.opened) != 0 || !strings.Contains(out, "Project engine\n") || strings.Contains(out, "serving at") || errw != "" {
			t.Errorf("%v: exit %d %v %q %q", args, code, stub.opened, out, errw)
		}
	}
}

func TestViewerTakenPort(t *testing.T) {
	_, stub := projectSetup(t)
	folder := testutil.Copy(t, graphExample)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	viewerPort = busy.Addr().(*net.TCPAddr).Port
	code, _, errw := run("explorer", folder)
	if code != ExitOK || len(stub.opened) != 1 || stub.opened[0] == "http://"+busy.Addr().String()+"/" {
		t.Errorf("usual port taken: exit %d %v %q", code, stub.opened, errw)
	}
	stub.opened = nil
	code, _, errw = run("explorer", folder, "--port", strconv.Itoa(viewerPort))
	if code != ExitUsage || len(stub.opened) != 0 || !strings.Contains(errw, "in use") {
		t.Errorf("given port taken: exit %d %v %q", code, stub.opened, errw)
	}
	if code, _, errw := run("explorer", folder, "--port", "70000"); code != ExitUsage || !strings.Contains(errw, "not a port") {
		t.Errorf("bad port: exit %d %q", code, errw)
	}
}

func TestViewerFailingBrowser(t *testing.T) {
	projectSetup(t)
	folder := testutil.Copy(t, graphExample)
	openBrowser = func(string) error { return errors.New("no display") }
	code, out, errw := run("explorer", folder)
	if code != ExitOK || !strings.Contains(out, "serving at http://") || !strings.Contains(out, "stopping after inactivity") {
		t.Errorf("exit %d %q", code, out)
	}
	if !strings.Contains(errw, "could not open the browser (no display); open http://127.0.0.1:") {
		t.Errorf("errw %q", errw)
	}
}

// browserOpen is run against stand-ins only: PATH holds nothing else.
func TestBrowserOpen(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	// A loaded machine may take long to run a script.
	wait := browserWait
	t.Cleanup(func() { browserWait = wait })
	browserWait = time.Minute
	if err := browserOpen("http://127.0.0.1:1/"); err == nil {
		t.Error("no opener on PATH: no error")
	}
	stand := func(script string) {
		for _, name := range []string{"open", "xdg-open"} {
			if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	stand("exit 3")
	if err := browserOpen("http://127.0.0.1:1/"); err == nil {
		t.Error("a failing opener: no error")
	}
	stand(`test "$1" = http://127.0.0.1:1/`)
	if err := browserOpen("http://127.0.0.1:1/"); err != nil {
		t.Error(err)
	}
}

func TestViewerNotPackaged(t *testing.T) {
	h, stub := projectSetup(t)
	codeRepo(t, "engine")
	packagedExplorer = nil
	isTerminal = func() bool { return true }
	stdin = strings.NewReader("n\n")
	for _, args := range [][]string{{"explorer"}} {
		code, out, errw := run(args...)
		if code != ExitUsage || out != "" || !strings.Contains(errw, "make build-explorer") || !strings.Contains(errw, "--page") {
			t.Errorf("%v: exit %d %q %q", args, code, out, errw)
		}
	}
	if len(stub.opened) != 0 {
		t.Error(stub.opened)
	}
	untouched(t, h)
}

func TestHereAsksToStartAProject(t *testing.T) {
	h, stub := projectSetup(t)
	codeRepo(t, "engine")
	isTerminal = func() bool { return true }
	stdin = strings.NewReader("n\n")
	code, out, errw := run(".")
	if code != ExitOK || !strings.Contains(out, "n  start a new project") || !strings.Contains(out, "started project engine") ||
		!strings.Contains(out, "Project engine\n") {
		t.Fatalf("exit %d %q %q", code, out, errw)
	}
	if len(listed(t, h)) != 1 || len(stub.opened) != 0 {
		t.Errorf("projects %v, opened %v", listed(t, h), stub.opened)
	}
}

func TestHereAsksToAddToAProject(t *testing.T) {
	h, stub := projectSetup(t)
	for _, name := range []string{"alpha", "beta"} {
		codeRepo(t, name)
		if code, _, errw := run("project", "new"); code != ExitOK {
			t.Fatal(errw)
		}
	}
	web := codeRepo(t, "web")
	isTerminal = func() bool { return true }
	stdin = strings.NewReader("2\n")
	code, out, errw := run(".")
	if code != ExitOK || !strings.Contains(out, "1  add it to alpha") || !strings.Contains(out, "added repository web to project beta") {
		t.Fatalf("exit %d %q %q", code, out, errw)
	}
	got := listed(t, h)
	if len(got[0].Repositories) != 1 || len(got[1].Repositories) != 2 || got[1].Repositories[1].Path != web || len(stub.opened) != 0 ||
		!strings.Contains(out, "Project beta\n") {
		t.Errorf("%+v %v", got, stub.opened)
	}
}

func TestHereWithNoAnswer(t *testing.T) {
	h, stub := projectSetup(t)
	codeRepo(t, "engine")
	isTerminal = func() bool { return true }
	for _, answer := range []string{"", "n", "\n", "yes\n", "0\n", "1\n"} {
		stdin = strings.NewReader(answer)
		code, _, errw := run(".")
		if code != ExitProblems || !strings.Contains(errw, "nothing was done") {
			t.Errorf("%q: exit %d %q", answer, code, errw)
		}
	}
	if len(stub.opened) != 0 {
		t.Error(stub.opened)
	}
	untouched(t, h)
}

func TestHereWithNoTerminal(t *testing.T) {
	h, stub := projectSetup(t)
	codeRepo(t, "engine")
	stdin = strings.NewReader("n\n")
	code, out, errw := run(".")
	if code != ExitProblems || out != "" || !strings.Contains(errw, "forma project new\n") || !strings.Contains(errw, "forma project add <project>\n") {
		t.Errorf("exit %d %q %q", code, out, errw)
	}
	if len(stub.opened) != 0 {
		t.Error(stub.opened)
	}
	untouched(t, h)
}

func TestHereOutsideARepository(t *testing.T) {
	h, _ := projectSetup(t)
	t.Chdir(realDir(t))
	isTerminal = func() bool { return true }
	code, out, errw := run(".")
	if code != ExitProblems || out != "" || !strings.Contains(errw, "needs a git repository") {
		t.Errorf("exit %d %q %q", code, out, errw)
	}
	untouched(t, h)
}

func TestRelativeHome(t *testing.T) {
	projectSetup(t)
	codeRepo(t, "engine")
	t.Setenv(project.HomeVariable, "relative")
	for _, args := range [][]string{{"."}, {"project", "new"}, {"project", "add", "x"}, {"project", "list"}, {"project", "open", "x"}} {
		if code, _, errw := run(args...); code != ExitUsage || !strings.Contains(errw, "absolute") {
			t.Errorf("%v: exit %d %q", args, code, errw)
		}
	}
}

func TestDevNullIsNoTerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if terminal(f) {
		t.Error("/dev/null is a terminal")
	}
}

func TestChangeWarnsOfUnreadableProject(t *testing.T) {
	h, _ := projectSetup(t)
	broken := filepath.Join(h.Dir, "projects", "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	app, tool := codeRepo(t, "app"), codeRepo(t, "tool")
	for _, args := range [][]string{{"project", "new", app}, {"project", "add", "app", tool}} {
		var out, errw strings.Builder
		if code := Run(args, &out, &errw); code != ExitOK || !strings.Contains(errw.String(), broken) {
			t.Errorf("%v: %d, %q", args, code, errw.String())
		}
	}
}

func TestProjectVersionAndItemID(t *testing.T) {
	h, _ := projectSetup(t)
	codeRepo(t, "engine")
	if code, _, errw := run("project", "new", "--name", "shop"); code != ExitOK {
		t.Fatal(errw)
	}
	p := listed(t, h)[0]
	code, out, errw := run("project", "version", p.Name)
	if code != ExitOK || out != "version: 0.1.0\nexposed items: no change\nproposed: none, nothing in the graph changed\n" {
		t.Errorf("%d %q %q", code, out, errw)
	}
	if code, out, errw = run("project", "version", p.Name, "0.2.0"); code != ExitOK || !strings.Contains(out, "is at version 0.2.0") {
		t.Errorf("%d %q %q", code, out, errw)
	}
	if code, _, errw = run("project", "version", p.Name, "0.2.0"); code != ExitUsage || !strings.Contains(errw, "not higher") {
		t.Errorf("%d %q", code, errw)
	}

	products, err := filepath.Glob(filepath.Join(p.Dir, "graph", "PROD-*"))
	if err != nil || len(products) != 1 {
		t.Fatal(products, err)
	}
	system, _ := arch.Mint("system")
	folder := filepath.Join(p.Dir, "graph", system)
	manifest := `{"forma":"node","version":1,"id":"` + system + `","kind":"system","name":"till","parent":"` +
		filepath.Base(products[0]) + `","files":[],"exposes":[{"names":["buy"]}]}`
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "node.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errw = run("id", "--expose", "buy", p.Dir, "till")
	id := strings.TrimSpace(out)
	if code != ExitOK || !arch.IsExposureID(id) {
		t.Fatalf("%d %q %q", code, out, errw)
	}
	if code, out, errw = run("id", p.Dir, "till", "--expose", "buy"); code != ExitOK || strings.TrimSpace(out) != id {
		t.Errorf("the ID changed: %d %q %q", code, out, errw)
	}
	if code, _, errw = run("id", "--expose", "sell", p.Dir, "till"); code != ExitUsage || !strings.Contains(errw, "buy") {
		t.Errorf("%d %q", code, errw)
	}
}

// Before forma . asks about a repository that holds others, it says which the
// answer is about. An opened project is shown with no such line.
func TestDotSaysWhichRepositoryIsAskedAbout(t *testing.T) {
	projectSetup(t)
	isTerminal = func() bool { return false }
	top := codeRepo(t, "shop")
	t.Chdir(top)
	initAt := func(path string) {
		t.Helper()
		if out, err := exec.Command("git", "init", "--quiet", filepath.Join(top, path)).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	said := func() string {
		t.Helper()
		_, _, errw := run(".")
		line, _, _ := strings.Cut(errw, "\n")
		if !strings.Contains(line, "holds others") {
			return ""
		}
		return line
	}
	// What is not looked for: hidden and vendored folders, a .git file as of
	// a submodule or worktree, and what is further down.
	initAt(".cache/x")
	initAt("vendor/x")
	initAt("a/b/c")
	if err := os.MkdirAll(filepath.Join(top, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "sub", ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if line := said(); line != "" {
		t.Fatalf("with none to name: %q", line)
	}
	initAt("libs/a")
	want := `forma: this repository holds others ("libs/a"): the question is about this one; for another, run forma . in its folder`
	if line := said(); line != want {
		t.Fatalf("got  %q\nwant %q", line, want)
	}
	for _, path := range []string{"libs/b", "libs/c", "web"} {
		initAt(path)
	}
	want = `forma: this repository holds others ("libs/a", "libs/b", "libs/c" and more): the question is about this one; for another, run forma . in its folder`
	if line := said(); line != want {
		t.Fatalf("got  %q\nwant %q", line, want)
	}
	t.Chdir(filepath.Join(top, "libs"))
	if line := said(); line != "" {
		t.Fatalf("below the top: %q", line)
	}
	// With a project, one of the inner repositories among its own, nothing.
	t.Chdir(top)
	mustRun(t, "project", "new")
	mustRun(t, "project", "add", "shop", filepath.Join(top, "libs", "a"))
	if code, _, errw := run("."); code != ExitOK || errw != "" {
		t.Fatalf("exit %d %q", code, errw)
	}
}
