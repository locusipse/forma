package project

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/locusipse/forma/internal/arch"
)

// tmp is a temporary folder with its links resolved, as the package records
// paths.
func tmp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// identity is what the tests' git configuration names.
const identity = "[user]\n\tname = Person\n\temail = person@example.com\n"

// setup keeps git away from the user's settings and returns a new home.
func setup(t *testing.T) Home {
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
	user := tmp(t)
	write(t, filepath.Join(user, ".gitconfig"), identity)
	t.Setenv("HOME", user)
	t.Setenv("XDG_CONFIG_HOME", tmp(t))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("EMAIL", "")
	os.Unsetenv("EMAIL")
	home := filepath.Join(tmp(t), "home")
	t.Setenv(HomeVariable, home)
	h, err := DefaultHome()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always"}, args...)
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// newRepo makes a repository with one commit in a folder called name, with
// origin set when remote is not empty.
func newRepo(t *testing.T, name, remote string) string {
	t.Helper()
	dir := filepath.Join(tmp(t), name)
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "init", "--quiet", "-b", "main")
	write(t, filepath.Join(dir, "sub", "a.txt"), "a\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "--quiet", "-m", "one")
	if remote != "" {
		run(t, dir, "remote", "add", "origin", remote)
	}
	return dir
}

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// snapshot is every file of a folder with its content and mode.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var out bytes.Buffer
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(&out, "%s %v\n", path, info.Mode())
		if info.Mode().IsRegular() {
			out.WriteString(read(t, path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func create(t *testing.T, h Home, dir, name, as string) Project {
	t.Helper()
	p, err := h.Create(dir, name, as)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func add(t *testing.T, h Home, ref, dir, as string, want Outcome) AddResult {
	t.Helper()
	r, err := h.Add(ref, dir, as)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != want {
		t.Fatalf("Add(%s, %s, %q): outcome %d, want %d", ref, dir, as, r.Outcome, want)
	}
	return r
}

func claims(t *testing.T, h Home, dir, want string) {
	t.Helper()
	p, ok, err := h.Find(dir)
	if err != nil {
		t.Fatalf("Find(%s): %v", dir, err)
	}
	if got := p.Name; got != want || ok != (want != "") {
		t.Fatalf("Find(%s) = %q, %v; want %q", dir, got, ok, want)
	}
}

func TestDefaultHome(t *testing.T) {
	user := tmp(t)
	t.Setenv("HOME", user)
	t.Setenv(HomeVariable, "")
	if h, err := DefaultHome(); err != nil || h.Dir != filepath.Join(user, ".forma") {
		t.Errorf("DefaultHome() = %v, %v", h, err)
	}
	t.Setenv(HomeVariable, "relative/home")
	if _, err := DefaultHome(); err == nil {
		t.Error("a relative home passed")
	}
}

func TestCreate(t *testing.T) {
	h := setup(t)
	repo := newRepo(t, "engine", "https://user:s3cret@example.com/o/engine.git")
	write(t, filepath.Join(repo, "untracked"), "u\n")
	before := snapshot(t, repo)
	status := run(t, repo, "status", "--porcelain")

	p := create(t, h, filepath.Join(repo, "sub"), "my.app", "")
	if snapshot(t, repo) != before || run(t, repo, "status", "--porcelain") != status {
		t.Error("creating changed the repository")
	}
	if p.Name != "my.app" || !arch.IsProjectID(p.ID) || p.Dir != filepath.Join(h.Dir, "projects", "my.app") {
		t.Errorf("project %+v", p)
	}
	want := Repository{"engine", "https://example.com/o/engine.git", repo}
	if len(p.Repositories) != 1 || p.Repositories[0] != want {
		t.Errorf("repositories %+v, want %+v", p.Repositories, want)
	}
	manifest := read(t, filepath.Join(p.Dir, ManifestFile))
	for _, secret := range []string{"s3cret", "user", repo} {
		if strings.Contains(manifest, secret) {
			t.Errorf("the manifest holds %q:\n%s", secret, manifest)
		}
	}
	g, problems, err := arch.Load(filepath.Join(p.Dir, GraphDir))
	if err != nil || len(problems) != 0 || len(g.Nodes) != 1 {
		t.Errorf("the new graph: %v, %v", problems, err)
	}
	if out := run(t, p.Dir, "rev-parse", "--show-toplevel"); strings.TrimSpace(out) != p.Dir {
		t.Errorf("the project folder is no repository of its own: %s", out)
	}
	if out := run(t, p.Dir, "log", "--format=%an <%ae>|%cn|%s"); out != "Person <person@example.com>|Person|Create project my.app\n" {
		t.Errorf("the commits of the new project: %q", out)
	}
	if out := run(t, p.Dir, "status", "--porcelain", "--ignored"); out != "" {
		t.Errorf("the new project folder is not clean: %s", out)
	}
	if out := committed(t, p.Dir); len(out) != 4 || out[0] != ".gitignore" || out[3] != ManifestFile {
		t.Errorf("committed %q", out)
	}
	if out := run(t, p.Dir, "remote"); out != "" {
		t.Errorf("the project folder has a remote: %s", out)
	}
	claims(t, h, repo, "my.app")
	claims(t, h, filepath.Join(repo, "sub"), "my.app")
	claims(t, h, p.Dir, "my.app")
	claims(t, h, filepath.Join(p.Dir, GraphDir), "my.app")

	link := filepath.Join(tmp(t), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	claims(t, h, filepath.Join(link, "sub"), "my.app")

	for _, ref := range []string{p.ID, "my.app"} {
		if got, err := h.Get(ref); err != nil || got.ID != p.ID {
			t.Errorf("Get(%s) = %v, %v", ref, got, err)
		}
	}
	if r := add(t, h, p.ID, link, "other", Already); r.Name != "engine" {
		t.Errorf("name %q", r.Name)
	}
	if _, err := h.Add("my.app", p.Dir, ""); err == nil {
		t.Error("a project folder was added as a repository")
	}
}

func TestLocalRemoteStaysOut(t *testing.T) {
	h := setup(t)
	origin := newRepo(t, "origin", "")
	for i, remote := range []string{origin, "file://" + origin, "../origin"} {
		repo := newRepo(t, fmt.Sprintf("r%d", i), remote)
		p := create(t, h, repo, "", "")
		if m := read(t, filepath.Join(p.Dir, ManifestFile)); strings.Contains(m, "remote") || strings.Contains(m, "origin") {
			t.Errorf("remote %s is in the manifest:\n%s", remote, m)
		}
	}
}

func TestOneProjectPerRepository(t *testing.T) {
	h := setup(t)
	const remote = "https://example.com/o/engine"
	repo := newRepo(t, "engine", remote)
	clone := newRepo(t, "clone", "git@example.com:o/engine.git")
	other := newRepo(t, "other", "")
	create(t, h, repo, "one", "")
	two := create(t, h, other, "two", "")
	before := snapshot(t, h.Dir)

	for what, dir := range map[string]string{"path": filepath.Join(repo, "sub"), "remote": clone} {
		var held *HeldError
		if _, err := h.Add("two", dir, ""); !errors.As(err, &held) || held.Project.Name != "one" {
			t.Errorf("add by %s: %v", what, err)
		}
		held = nil
		if _, err := h.Create(dir, "three", ""); !errors.As(err, &held) || held.Project.Name != "one" {
			t.Errorf("create by %s: %v", what, err)
		}
	}
	if _, err := h.Create(newRepo(t, "free", ""), "TWO", ""); err == nil {
		t.Error("a second project was named two")
	}
	if _, err := h.Add("two", newRepo(t, "bad name", ""), ""); !errors.Is(err, ErrBadName) {
		t.Errorf("a repository folder with a space: %v", err)
	}
	if _, err := h.Add("two", newRepo(t, "free", ""), "../x"); !errors.Is(err, ErrBadName) {
		t.Errorf("a path as a name: %v", err)
	}
	// other is recorded under its name: another repository cannot take it.
	if _, err := h.Add("two", newRepo(t, "other", ""), ""); err == nil {
		t.Error("a live name was bound to another repository")
	}
	// A second clone of the remote is not bound over the first.
	if _, err := h.Add("one", clone, ""); err == nil {
		t.Error("a second clone was bound while the first is live")
	}
	if snapshot(t, h.Dir) != before {
		t.Error("a refusal changed the home")
	}
	claims(t, h, clone, "one")
	if snapshot(t, h.Dir) != before {
		t.Error("finding a second clone changed the home")
	}
	if r := add(t, h, two.ID, other, "", Already); r.Name != "other" {
		t.Errorf("name %q", r.Name)
	}
	claims(t, h, newRepo(t, "unclaimed", ""), "")
}

func TestWorktreeAndSubmodule(t *testing.T) {
	h := setup(t)
	lib := newRepo(t, "lib", "")
	repo := newRepo(t, "app", "")
	run(t, repo, "submodule", "add", "--quiet", lib, "extern/lib")
	run(t, repo, "commit", "--quiet", "-m", "lib")
	tree := filepath.Join(tmp(t), "tree")
	run(t, repo, "worktree", "add", "--quiet", tree)
	sub := filepath.Join(repo, "extern", "lib")

	// Made from the worktree, the project records the main repository.
	p := create(t, h, filepath.Join(tree, "sub"), "", "")
	if p.Name != "app" || p.Repositories[0].Path != repo {
		t.Fatalf("project %+v", p)
	}
	claims(t, h, repo, "app")
	claims(t, h, tree, "app")
	claims(t, h, filepath.Join(repo, ".git"), "app")
	add(t, h, "app", tree, "", Already)

	claims(t, h, sub, "")
	lp := create(t, h, sub, "", "")
	if lp.Name != "lib" || lp.Repositories[0].Path != sub {
		t.Fatalf("submodule project %+v", lp)
	}
	claims(t, h, sub, "lib")
	claims(t, h, repo, "app")
}

func TestBareWithWorktrees(t *testing.T) {
	h := setup(t)
	bare := filepath.Join(tmp(t), "tool.git")
	run(t, newRepo(t, "src", ""), "clone", "--quiet", "--bare", ".", bare)
	one, two := filepath.Join(tmp(t), "one"), filepath.Join(tmp(t), "two")
	run(t, bare, "worktree", "add", "--quiet", "-b", "one", one)
	run(t, bare, "worktree", "add", "--quiet", "-b", "two", two)
	p := create(t, h, one, "", "")
	if p.Name != "tool" || p.Repositories[0].Path != bare {
		t.Fatalf("project %+v", p)
	}
	claims(t, h, two, "tool")
}

func TestInheritedGitVariables(t *testing.T) {
	h := setup(t)
	repo, hook, tool := newRepo(t, "app", ""), newRepo(t, "hook", ""), newRepo(t, "tool", "")
	t.Setenv("GIT_DIR", filepath.Join(hook, ".git"))
	t.Setenv("GIT_WORK_TREE", hook)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(hook, ".git", "index"))
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(hook, ".git", "objects"))
	t.Setenv("GIT_AUTHOR_NAME", "Other")
	before := snapshot(t, hook)
	p := create(t, h, repo, "", "")
	add(t, h, p.ID, tool, "", Added)
	if p.Repositories[0].Path != repo {
		t.Errorf("path %s, want %s", p.Repositories[0].Path, repo)
	}
	if snapshot(t, hook) != before {
		t.Error("the hook's repository changed")
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"} {
		os.Unsetenv(v)
	}
	if out := run(t, p.Dir, "log", "--format=%an|%cn"); out != "Other|Person\nOther|Person\n" {
		t.Errorf("the identity of the environment: %q", out)
	}
}

func TestOutsideARepository(t *testing.T) {
	h := setup(t)
	dir := tmp(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", "") // dropped by the package
	if _, _, err := h.Find(dir); !errors.Is(err, ErrNoRepository) {
		t.Errorf("Find: %v", err)
	}
	if _, err := h.Create(dir, "x", ""); !errors.Is(err, ErrNoRepository) {
		t.Errorf("Create: %v", err)
	}
	if _, err := h.Add("x", newRepo(t, "r", ""), ""); err == nil {
		t.Error("a project that is not there took a repository")
	}
	if projects, problems, err := h.List(); len(projects)+len(problems) != 0 || err != nil {
		t.Errorf("List: %v, %v, %v", projects, problems, err)
	}
	claims(t, h, newRepo(t, "free", ""), "")
	if _, err := os.Stat(h.Dir); !errors.Is(err, fs.ErrNotExist) {
		t.Error("looking made the home")
	}
}

func TestMovedRepository(t *testing.T) {
	h := setup(t)
	withRemote := newRepo(t, "engine", "https://example.com/o/engine")
	without := newRepo(t, "tool", "")
	p := create(t, h, withRemote, "app", "")
	add(t, h, "app", without, "", Added)
	manifest := read(t, filepath.Join(p.Dir, ManifestFile))

	moved, moved2 := filepath.Join(tmp(t), "elsewhere"), filepath.Join(tmp(t), "renamed")
	for from, to := range map[string]string{withRemote: moved, without: moved2} {
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := h.Get("app"); err != nil || got.Repositories[0].Path != "" || got.Repositories[1].Path != "" {
		t.Errorf("a gone path is listed: %+v, %v", got, err)
	}
	claims(t, h, moved, "app") // by remote, which records the path
	claims(t, h, moved2, "")
	add(t, h, "app", moved2, "tool", Bound)
	claims(t, h, moved2, "app")
	if n := commits(t, p.Dir); n != 2 {
		t.Errorf("binding made a commit: %d commits", n)
	}
	got, err := h.Get("app")
	if err != nil || got.Repositories[0].Path != moved || got.Repositories[1].Path != moved2 {
		t.Errorf("paths %+v, %v", got.Repositories, err)
	}
	if read(t, filepath.Join(p.Dir, ManifestFile)) != manifest {
		t.Error("binding wrote the manifest")
	}
}

func TestCopiedProject(t *testing.T) {
	h := setup(t)
	engine := newRepo(t, "engine", "https://example.com/o/engine")
	tool := newRepo(t, "tool", "")
	p := create(t, h, engine, "app", "")
	add(t, h, "app", tool, "", Added)

	second := Home{Dir: filepath.Join(tmp(t), "second")}
	copied := filepath.Join(second.Dir, "projects", "app")
	if err := os.CopyFS(copied, os.DirFS(p.Dir)); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, copied)
	got, err := second.Get("app")
	if err != nil || got.ID != p.ID || got.Repositories[0].Path != "" {
		t.Fatalf("Get: %+v, %v", got, err)
	}
	claims(t, second, engine, "app")
	claims(t, second, tool, "")
	// Under the remote's name, whatever the folder is called here.
	clone := newRepo(t, "tool-clone", "")
	add(t, second, p.ID, clone, "tool", Bound)
	claims(t, second, clone, "app")
	if snapshot(t, copied) != before {
		t.Error("opening the copy changed the project folder")
	}
}

func TestBrokenProject(t *testing.T) {
	h := setup(t)
	good := create(t, h, newRepo(t, "good", ""), "", "")
	bad := newRepo(t, "bad", "")
	p := create(t, h, bad, "", "")
	file := filepath.Join(p.Dir, ManifestFile)
	manifest := read(t, file)
	for what, text := range map[string]string{
		"unknown key":     strings.Replace(manifest, `"forma"`, `"path": "x", "forma"`, 1),
		"key in capitals": strings.Replace(manifest, `"name"`, `"Name"`, 1),
		"repeated key":    strings.Replace(manifest, `"version": 1`, `"version": 1, "version": 1`, 1),
		"version":         strings.Replace(manifest, `"version": 1`, `"version": 2`, 1),
		"name":            strings.Replace(manifest, `"name": "bad"`, `"name": "../bad"`, 1),
		"duplicate name":  strings.Replace(manifest, `"repositories": [`, `"repositories": [{"name": "bad"},`, 1),
		"null":            strings.Replace(manifest, `"name": "bad"`, `"name": null`, 1),
		"duplicate id":    strings.Replace(manifest, p.ID, good.ID, 1),
	} {
		write(t, file, text)
		projects, problems, err := h.List()
		// Of two folders with one ID, the first by name is kept.
		if what == "duplicate id" {
			if err != nil || len(projects) != 1 || len(problems) != 1 {
				t.Errorf("%s: %v, %v, %v", what, projects, problems, err)
			}
			continue
		}
		if err != nil || len(projects) != 1 || projects[0].ID != good.ID ||
			len(problems) != 1 || !strings.Contains(problems[0].Err.Error(), file) {
			t.Errorf("%s: %v, %v, %v", what, projects, problems, err)
		}
		if _, _, err := h.Find(bad); err == nil {
			t.Errorf("%s: its repository was found without an error", what)
		}
		if _, err := h.Add("good", bad, ""); err == nil {
			t.Errorf("%s: its repository was taken by another project", what)
		}
	}
	write(t, h.repositories(), `{"forma":"repositories","version":1,"repositories":[],"x":1}`)
	if _, _, err := h.List(); err == nil || !strings.Contains(err.Error(), h.repositories()) {
		t.Errorf("repositories.json: %v", err)
	}
}

func TestFailedCreationLeavesNothing(t *testing.T) {
	h := setup(t)
	repo := newRepo(t, "app", "")
	empty := func(what string) {
		t.Helper()
		entries, err := os.ReadDir(filepath.Join(h.Dir, "projects"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) || len(entries) != 0 {
			t.Errorf("%s: left %v, %v", what, entries, err)
		}
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin, path := tmp(t), os.Getenv("PATH")
	script := "#!/bin/sh\ncase \" $* \" in *\" init \"*) exit 1;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	if _, err := h.Create(repo, "", ""); err == nil {
		t.Fatal("creation passed with a git that cannot init")
	}
	empty("git init")
	t.Setenv("PATH", path)
	// repositories.json cannot be written.
	if err := os.Chmod(h.Dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(h.Dir, 0o755) })
	if os.Geteuid() != 0 {
		if _, err := h.Create(repo, "", ""); err == nil {
			t.Error("creation passed in a home that cannot be written")
		}
		empty("repositories.json")
	}
}

func TestHomeInsideTheRepository(t *testing.T) {
	setup(t)
	repo := newRepo(t, "app", "")
	h := Home{Dir: filepath.Join(repo, "forma-home")}
	before := snapshot(t, repo)
	if _, err := h.Create(repo, "", ""); err == nil {
		t.Error("a home inside the repository was written")
	}
	if snapshot(t, repo) != before {
		t.Error("the repository changed")
	}
}

func TestConcurrentAdds(t *testing.T) {
	h := setup(t)
	create(t, h, newRepo(t, "first", ""), "app", "")
	var repos []string
	for i := range 8 {
		repos = append(repos, newRepo(t, fmt.Sprintf("r%d", i), ""))
	}
	var wg sync.WaitGroup
	for _, repo := range repos {
		wg.Go(func() {
			if _, err := h.Add("app", repo, ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	p, err := h.Get("app")
	if err != nil || len(p.Repositories) != 9 {
		t.Fatalf("%d repositories, %v", len(p.Repositories), err)
	}
	for _, r := range p.Repositories {
		if r.Path == "" {
			t.Errorf("%s has no path", r.Name)
		}
	}
}

// committed is the files of the last commit.
func committed(t *testing.T, dir string) []string {
	t.Helper()
	return strings.Fields(run(t, dir, "show", "--name-only", "--format=", "HEAD"))
}

func commits(t *testing.T, dir string) int {
	t.Helper()
	return strings.Count(run(t, dir, "log", "--format=%H"), "\n")
}

func TestAddCommitsOnlyTheManifest(t *testing.T) {
	h := setup(t)
	p := create(t, h, newRepo(t, "app", ""), "", "")
	at := func(name string) string { return filepath.Join(p.Dir, name) }
	write(t, at("staged"), "s\n")
	write(t, at("both"), "1\n")
	run(t, p.Dir, "add", "staged", "both")
	write(t, at("both"), "2\n")
	write(t, at(".gitignore"), ".forma/\nmine\n")
	write(t, at("untracked"), "u\n")
	status := run(t, p.Dir, "status", "--porcelain")
	index := run(t, p.Dir, "diff", "--cached")
	changes := run(t, p.Dir, "diff")

	add(t, h, "app", newRepo(t, "tool", ""), "", Added)
	if got := committed(t, p.Dir); len(got) != 1 || got[0] != ManifestFile || commits(t, p.Dir) != 2 {
		t.Errorf("committed %q", got)
	}
	if got := run(t, p.Dir, "status", "--porcelain"); got != status {
		t.Errorf("status %q, was %q", got, status)
	}
	if run(t, p.Dir, "diff", "--cached") != index || run(t, p.Dir, "diff") != changes {
		t.Error("the person's edits changed")
	}
}

func TestEditedManifestIsNotCommitted(t *testing.T) {
	h := setup(t)
	p := create(t, h, newRepo(t, "app", ""), "", "")
	tool := newRepo(t, "tool", "")
	file := filepath.Join(p.Dir, ManifestFile)
	clean := read(t, file)
	edited := strings.Replace(clean, `"name": "app"`, `"name":  "app"`, 1)
	refused := func(what string) {
		t.Helper()
		before := snapshot(t, h.Dir)
		if _, err := h.Add("app", tool, ""); err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: %v", what, err)
		}
		if snapshot(t, h.Dir) != before {
			t.Errorf("%s: the home changed", what)
		}
	}
	write(t, file, edited)
	refused("an edit")
	run(t, p.Dir, "add", ManifestFile)
	refused("a staged edit")
	write(t, file, clean)
	refused("an edit that is only staged")
}

func TestProjectFolderThatIsNoRepository(t *testing.T) {
	h := setup(t)
	// A home inside a repository: git would find the one around it.
	around := newRepo(t, "dotfiles", "")
	h.Dir = filepath.Join(around, ".forma")
	p := create(t, h, newRepo(t, "app", ""), "", "")
	if err := os.RemoveAll(filepath.Join(p.Dir, ".git")); err != nil {
		t.Fatal(err)
	}
	head := run(t, around, "rev-parse", "HEAD")
	if _, err := h.Add("app", newRepo(t, "tool", ""), ""); err == nil {
		t.Error("a folder that is no repository took a commit")
	}
	if run(t, around, "rev-parse", "HEAD") != head {
		t.Error("the repository around the home took a commit")
	}
}

func TestNoIdentity(t *testing.T) {
	h := setup(t)
	app, tool := newRepo(t, "app", ""), newRepo(t, "tool", "")
	config := filepath.Join(os.Getenv("HOME"), ".gitconfig")
	write(t, config, "")
	says := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "git config --global user.email") {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err := h.Create(app, "", "")
	says("create", err)
	if entries, err := os.ReadDir(filepath.Join(h.Dir, "projects")); err != nil || len(entries) != 0 {
		t.Errorf("left %v, %v", entries, err)
	}
	if _, err := os.Stat(h.repositories()); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a path was recorded")
	}

	write(t, config, identity)
	create(t, h, app, "", "")
	write(t, config, "")
	before := snapshot(t, h.Dir)
	_, err = h.Add("app", tool, "")
	says("add", err)
	if snapshot(t, h.Dir) != before {
		t.Error("add changed the home")
	}
}

func TestHooksAndSigningDoNotRun(t *testing.T) {
	h := setup(t)
	app, tool := newRepo(t, "app", ""), newRepo(t, "tool", "")
	hooks, ran := tmp(t), filepath.Join(tmp(t), "ran")
	script := []byte("#!/bin/sh\necho \"$0\" >>'" + ran + "'\nexit 1\n")
	for _, name := range []string{"pre-commit", "prepare-commit-msg", "commit-msg", "post-commit",
		"post-index-change", "reference-transaction", "sign"} {
		if err := os.WriteFile(filepath.Join(hooks, name), script, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(os.Getenv("HOME"), ".gitconfig"), identity+
		"[core]\n\thooksPath = "+hooks+"\n[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = "+filepath.Join(hooks, "sign")+"\n")
	create(t, h, app, "", "")
	add(t, h, "app", tool, "", Added)
	if _, err := os.Stat(ran); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ran: %s", read(t, ran))
	}
}

func TestFailedCommitLeavesTheManifest(t *testing.T) {
	h := setup(t)
	p := create(t, h, newRepo(t, "app", ""), "", "")
	// Another git command holds the index.
	write(t, filepath.Join(p.Dir, ".git", "index.lock"), "")
	before := snapshot(t, h.Dir)
	if _, err := h.Add("app", newRepo(t, "tool", ""), ""); err == nil {
		t.Fatal("add passed without a commit")
	}
	if snapshot(t, h.Dir) != before {
		t.Error("the home changed")
	}
}

func TestUncommittedEntryIsNotSuccess(t *testing.T) {
	h := setup(t)
	p := create(t, h, newRepo(t, "app", ""), "", "")
	tool := newRepo(t, "tool", "https://example.com/o/tool")
	file := filepath.Join(p.Dir, ManifestFile)
	// What a command killed before its commit leaves.
	write(t, file, strings.Replace(read(t, file), `"repositories": [`,
		`"repositories": [{"name": "tool", "remote": "https://example.com/o/tool"},`, 1))
	for _, what := range []string{"written", "staged", "recorded"} {
		switch what {
		case "staged":
			run(t, p.Dir, "add", ManifestFile)
		case "recorded": // finding it by remote records the path
			claims(t, h, tool, "app")
		}
		before := snapshot(t, h.Dir)
		if r, err := h.Add("app", tool, ""); err == nil || !strings.Contains(err.Error(), "not committed") {
			t.Errorf("%s: %+v, %v", what, r, err)
		}
		if snapshot(t, h.Dir) != before {
			t.Errorf("%s: the home changed", what)
		}
	}
	run(t, p.Dir, "commit", "--quiet", "-m", "tool")
	add(t, h, "app", tool, "", Already)
}

func TestInterruptDuringCommit(t *testing.T) {
	h := setup(t)
	app, tool := newRepo(t, "app", ""), newRepo(t, "tool", "")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// This git interrupts its caller, the test, when it is asked to commit, and
	// notes whether it shares the caller's process group.
	bin, shared := tmp(t), filepath.Join(tmp(t), "shared")
	script := "#!/bin/sh\ncase \" $* \" in *\" commit \"*)\n" +
		"[ \"$(ps -o pgid= -p $$)\" = \"$(ps -o pgid= -p $PPID)\" ] && : >'" + shared + "'\n" +
		"kill -INT $PPID; sleep 0.2;;\nesac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	p := create(t, h, app, "", "")
	add(t, h, "app", tool, "", Added)
	if n := commits(t, p.Dir); n != 2 {
		t.Errorf("%d commits", n)
	}
	claims(t, h, tool, "app")
	if _, err := os.Stat(shared); !errors.Is(err, fs.ErrNotExist) {
		t.Error("git is in the process group a terminal interrupts")
	}
}

func TestAmbiguousClaims(t *testing.T) {
	h := setup(t)
	const https, ssh = "https://example.com/o/engine", "git@example.com:o/engine.git"
	one := create(t, h, newRepo(t, "a", https), "one", "")
	two := create(t, h, newRepo(t, "b", ""), "two", "")
	file := filepath.Join(two.Dir, ManifestFile)
	write(t, file, strings.Replace(read(t, file), `"name": "b"`, `"name": "b", "remote": "`+ssh+`"`, 1))
	if err := os.Remove(h.repositories()); err != nil {
		t.Fatal(err)
	}
	clone := newRepo(t, "clone", https)
	before := snapshot(t, h.Dir)
	claims(t, h, clone, "")
	if snapshot(t, h.Dir) != before {
		t.Error("a remote of two projects recorded a path")
	}

	write(t, h.repositories(), fmt.Sprintf(`{"forma":"repositories","version":1,"repositories":[`+
		`{"project":%q,"name":"a","path":%q},{"project":%q,"name":"b","path":%q}]}`, one.ID, clone, two.ID, clone))
	if p, ok, err := h.Find(clone); ok || err == nil || !strings.Contains(err.Error(), "two projects") {
		t.Errorf("a path of two projects: %q, %v, %v", p.Name, ok, err)
	}
}

func TestSameFolderNameOtherRemote(t *testing.T) {
	h := setup(t)
	tool := newRepo(t, "tool", "https://example.com/o/tool")
	create(t, h, tool, "", "")
	if err := os.RemoveAll(tool); err != nil {
		t.Fatal(err)
	}
	other := newRepo(t, "tool", "https://example.com/other/thing")
	before := snapshot(t, h.Dir)
	if _, err := h.Add("tool", other, ""); err == nil || !strings.Contains(err.Error(), "--as tool") {
		t.Errorf("another remote under the same folder name: %v", err)
	}
	if snapshot(t, h.Dir) != before {
		t.Error("the refusal changed the home")
	}
	add(t, h, "tool", other, "tool", Bound)
}

func TestLeftoversAndNoGit(t *testing.T) {
	h := setup(t)
	app := newRepo(t, "app", "")
	left := filepath.Join(h.Dir, "projects", ".new-123")
	if err := os.MkdirAll(filepath.Join(left, GraphDir), 0o755); err != nil {
		t.Fatal(err)
	}
	create(t, h, app, "", "")
	if _, err := os.Stat(left); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the folder of a killed creation is still there")
	}
	t.Setenv("PATH", tmp(t))
	if _, _, err := h.List(); err == nil || !strings.Contains(err.Error(), "git cannot be run") {
		t.Errorf("List without git: %v", err)
	}
}
