package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// folderOfRepos is a folder of three repositories, of which api requires lib,
// in a home of its own.
func folderOfRepos(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"HOME": root + "/h", "FORMA_HOME": root + "/f", "GIT_CONFIG_GLOBAL": root + "/gitconfig", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		t.Setenv(k, v)
	}
	// No maintenance: git would start it behind a test that then removes the folder.
	if err := os.WriteFile(root+"/gitconfig", []byte("[maintenance]\n\tauto = false\n[gc]\n\tauto = 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An inherited repository must not be written to.
	t.Setenv("GIT_DIR", root+"/nowhere")
	for name, text := range map[string]string{
		"lib.go": "module example.com/lib\n", "api": "module example.com/api\n\nrequire example.com/lib v1.0.0\n", "web": "module example.com/web\n",
	} {
		dir := filepath.Join(root, "w", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		gitOut(t, dir, "--git-dir=.git", "init", "--quiet")
		gitOut(t, dir, "--git-dir=.git", "--work-tree=.", "add", "-A")
		gitOut(t, dir, "--git-dir=.git", "--work-tree=.", "commit", "--quiet", "-m", "start")
	}
	return root
}

func TestProjectsAreMadeFromAFolder(t *testing.T) {
	root := folderOfRepos(t)
	w := root + "/w"
	var scan scanAnswer
	if err := json.Unmarshal([]byte(mustRun(t, "project", "scan", "--json", w)), &scan); err != nil {
		t.Fatal(err)
	}
	if len(scan.Repositories) != 3 || len(scan.Dependencies) != 1 || scan.Digest == "" || scan.Repositories[0].Project != nil {
		t.Fatalf("%+v", scan)
	}
	plan := func(digest string) string {
		return requestFile(t, map[string]any{"digest": digest,
			"projects": []map[string]any{
				{"name": "shop", "repositories": []string{"api", "web"}},
				{"name": "lib.go", "repositories": []string{"lib.go"}},
			}})
	}
	made := func(code int, args ...string) makeAnswer {
		t.Helper()
		got, out, errw := run(append([]string{"project", "make"}, args...)...)
		var a makeAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil || got != code {
			t.Fatalf("%v: %d %v %s%s", args, got, err, out, errw)
		}
		return a
	}
	tried := made(ExitOK, "--try", w, plan(scan.Digest))
	if tried.Plan == nil || len(tried.Plan.Projects) != 2 || len(tried.Plan.Links) != 1 {
		t.Fatalf("%+v", tried)
	}
	if _, err := os.Stat(root + "/f/projects/shop"); err == nil {
		t.Fatal("trying made a project")
	}
	// A plan of a folder that has changed since, and one that leaves a
	// repository out, make nothing.
	for _, bad := range []string{plan("0000"), requestFile(t, map[string]any{"projects": []map[string]any{{"name": "shop", "repositories": []string{"api"}}}})} {
		if code, _, _ := run("project", "make", w, bad); code != ExitProblems {
			t.Fatal(code)
		}
	}
	// As cut short after the first repository of the first project.
	mustRun(t, "project", "new", "--name", "shop", "--as", "api", w+"/api")
	a := made(ExitOK, w, plan(scan.Digest))
	if len(a.Made) != 2 || len(a.Failed) != 0 || len(a.Requires) != 1 || !a.Requires[0].Kept || len(a.Made[0].Repositories) != 2 {
		t.Fatalf("%+v", a)
	}
	shop := root + "/f/projects/shop"
	heads := func() string {
		return gitOut(t, shop, "--git-dir=.git", "rev-parse", "HEAD") + gitOut(t, root+"/f/projects/lib.go", "--git-dir=.git", "rev-parse", "HEAD")
	}
	before := heads()
	if s := gitOut(t, shop, "--git-dir=.git", "--work-tree=.", "status", "--porcelain"); s != "" {
		t.Fatal(s)
	}
	subject := gitOut(t, shop, "--git-dir=.git", "log", "-1", "--format=%s")
	if subject != "Record that this project requires lib.go" {
		t.Fatal(subject)
	}
	inbox := mustRun(t, "query", shop, "inbox")
	if !strings.Contains(inbox, "requires-lib-go-") {
		t.Fatal(inbox)
	}
	// Asked again it changes nothing.
	again := made(ExitOK, w, plan(scan.Digest))
	if len(again.Made) != 2 || !again.Requires[0].Kept || heads() != before {
		t.Fatalf("%+v", again)
	}
	// A note that a person has since edited is not committed for them.
	notes, err := filepath.Glob(shop + "/graph/DROP-*/text.md")
	if err != nil || len(notes) != 1 {
		t.Fatal(notes, err)
	}
	replaceIn(t, notes[0], "This project", "Mine: this project")
	made(ExitOK, w, plan(scan.Digest))
	if heads() != before {
		t.Fatal("a person's edit was committed")
	}
	// A key that is not known is refused, and nothing is made of it.
	odd := requestFile(t, map[string]any{"digset": "x", "projects": []any{}})
	if code, out, _ := run("project", "make", w, odd); code != ExitProblems || !strings.Contains(out, "digset") {
		t.Fatal(code, out)
	}
	// A project that cannot be made does not stop another.
	for _, name := range []string{"one", "two"} {
		dir := filepath.Join(root, "x", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gitOut(t, dir, "--git-dir=.git", "init", "--quiet")
	}
	if err := os.MkdirAll(root+"/f/projects/taken", 0o755); err != nil {
		t.Fatal(err)
	}
	part := made(ExitProblems, root+"/x", requestFile(t, map[string]any{
		"projects": []map[string]any{{"name": "taken", "repositories": []string{"one"}}, {"name": "fine", "repositories": []string{"two"}}},
		"requires": []map[string]any{{"from": "fine", "to": "taken", "why": "it says so"}},
	}))
	if len(part.Failed) != 1 || part.Failed[0].Project != "taken" || len(part.Made) != 1 || part.Made[0].Name != "fine" || part.Requires[0].Kept {
		t.Fatalf("%+v", part)
	}
}

// With a limit a run does one part at least and says what is left, so that a
// caller whose steps end after a while runs it until nothing is.
func TestProjectsAreMadeWithinALimit(t *testing.T) {
	root := folderOfRepos(t)
	plan := requestFile(t, map[string]any{"projects": []map[string]any{
		{"name": "shop", "repositories": []string{"api"}}, {"name": "web", "repositories": []string{"web"}}, {"name": "lib.go", "repositories": []string{"lib.go"}},
	}})
	for runs := 1; ; runs++ {
		code, out, errw := run("project", "make", "--limit", "1ns", root+"/w", plan)
		var a makeAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil {
			t.Fatal(code, err, out, errw)
		}
		if !a.More {
			if code != ExitOK || runs != 4 || len(a.Made) != 3 || len(a.Requires) != 1 || !a.Requires[0].Kept {
				t.Fatalf("run %d: %d %+v", runs, code, a)
			}
			return
		}
		if code != ExitProblems || runs > 4 || !strings.Contains(errw, "forma: ") {
			t.Fatalf("run %d: %d %s %+v", runs, code, errw, a)
		}
	}
}
