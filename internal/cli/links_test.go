package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/impact"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/testutil"
)

const (
	runItem  = "EXP-01a2a585-0d90-7689-9a19-bf85a08178b1"
	stopItem = "EXP-01a2a585-0d90-7689-9a19-bf85a08178b2"
)

// The provider "shop" exposes run and stop from its system api. The consumer
// "site" has app.linked, app.second, and app.user, which requires app.linked.
type linkPair struct {
	t              *testing.T
	h              project.Home
	shop, site     project.Project
	graph          testutil.Graph // the consumer's
	api            string         // the provider's system node
	linked, second string         // the consumer's manifests
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitAll(t *testing.T, p project.Project) string {
	t.Helper()
	gitOut(t, p.Dir, "add", "-A")
	gitOut(t, p.Dir, "commit", "--quiet", "--allow-empty", "-m", "a change")
	return gitOut(t, p.Dir, "rev-parse", "HEAD")
}

func mustRun(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errw := run(args...)
	if code != ExitOK {
		t.Fatalf("%v: exit %d\n%s%s", args, code, out, errw)
	}
	return out
}

func replaceIn(t *testing.T, file, old, with string) {
	t.Helper()
	src, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(src), old) {
		t.Fatalf("%s holds no %q: %v", file, old, err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(src), old, with, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, file string) string {
	t.Helper()
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func newLinkPair(t *testing.T) *linkPair {
	t.Helper()
	h, _ := projectSetup(t)
	codeRepo(t, "shop")
	mustRun(t, "project", "new")
	codeRepo(t, "site") // the current directory is the consumer's
	mustRun(t, "project", "new")
	p := &linkPair{t: t, h: h}
	for _, got := range listed(t, h) {
		if got.Name == "shop" {
			p.shop = got
		} else {
			p.site = got
		}
	}
	write := func(to project.Project, nodes ...testutil.Node) testutil.Graph {
		dir := filepath.Join(to.Dir, "graph")
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		g := testutil.WriteGraph(t, dir, nodes...)
		commitAll(t, to)
		return g
	}
	api := testutil.System("api")
	api.Props["exposes"] = []any{
		map[string]any{"id": runItem, "names": []any{"run"}, "promise": "one"},
		map[string]any{"id": stopItem, "names": []any{"stop"}, "promise": "one"},
	}
	g := write(p.shop, api)
	p.api = filepath.Join(g.Dir, g.ID("api"), "node.json")
	p.graph = write(p.site, testutil.System("app"), testutil.Lib("linked", "app"), testutil.Lib("second", "app"),
		testutil.Lib("user", "app", "linked"))
	p.linked = filepath.Join(p.graph.Dir, p.graph.ID("linked"), "node.json")
	p.second = filepath.Join(p.graph.Dir, p.graph.ID("second"), "node.json")
	return p
}

// promise changes the contract of an item, without committing.
func (p *linkPair) promise(item, from, to string) {
	p.t.Helper()
	src := readFile(p.t, p.api)
	at := strings.Index(src, item)
	entry := src[at:]
	entry = strings.Replace(entry, `"`+from+`"`, `"`+to+`"`, 1)
	if err := os.WriteFile(p.api, []byte(src[:at]+entry), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

// release commits the provider and sets its version.
func (p *linkPair) release(number string) string {
	p.t.Helper()
	commitAll(p.t, p.shop)
	mustRun(p.t, "project", "version", "shop", number)
	return gitOut(p.t, p.shop.Dir, "rev-parse", "HEAD")
}

// report runs link list or check with --json and wants the exit code.
func (p *linkPair) report(command string, want int) (project.LinkReport, string) {
	p.t.Helper()
	code, out, errw := run("link", command, "--json")
	var r project.LinkReport
	if err := json.Unmarshal([]byte(out), &r); code != want || err != nil {
		p.t.Fatalf("link %s: exit %d, %v\n%s%s", command, code, err, out, errw)
	}
	if r.Project != p.site.ID {
		p.t.Fatalf("project %s", r.Project)
	}
	return r, errw
}

func (p *linkPair) one(command string, want int) project.LinkStatus {
	p.t.Helper()
	r, _ := p.report(command, want)
	if len(r.Links) != 1 {
		p.t.Fatalf("%+v", r.Links)
	}
	return r.Links[0]
}

// base keeps a copy of the consumer's graph to compare with.
func (p *linkPair) base() string {
	p.t.Helper()
	base := p.t.TempDir()
	if err := os.CopyFS(filepath.Join(base, "graph"), os.DirFS(p.graph.Dir)); err != nil {
		p.t.Fatal(err)
	}
	return base
}

// stale is the units that forma impact reports as stale since base.
func (p *linkPair) stale(base string) string {
	p.t.Helper()
	var r impact.Report
	if err := json.Unmarshal([]byte(mustRun(p.t, "impact", "--json", p.site.Dir, base)), &r); err != nil {
		p.t.Fatal(err)
	}
	var names []string
	for _, u := range r.Units {
		names = append(names, u.Name)
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

func (p *linkPair) head() string { return gitOut(p.t, p.site.Dir, "rev-parse", "HEAD") }

// committed is the files of the consumer's last commit.
func (p *linkPair) committed() []string {
	return strings.Fields(gitOut(p.t, p.site.Dir, "show", "--name-only", "--format=", "HEAD"))
}

func (p *linkPair) rel(file string) string {
	return "graph/" + filepath.Base(filepath.Dir(file)) + "/node.json"
}

const staleByLinked = "app.linked app.user"

func TestLinkAdd(t *testing.T) {
	p := newLinkPair(t)
	before, start := readFile(t, p.linked), p.head()
	shopHead := gitOut(t, p.shop.Dir, "rev-parse", "HEAD")
	out := mustRun(t, "link", "add", "app.linked", "shop", "run")
	if !strings.Contains(out, "linked app.linked to run of project shop (latest)") {
		t.Error(out)
	}
	if got := p.committed(); !slices.Equal(got, []string{p.rel(p.linked)}) || p.head() == start {
		t.Error(got)
	}
	src := readFile(t, p.linked)
	if !strings.Contains(src, runItem) || !strings.Contains(src, shopHead) || strings.Contains(src, "shop") ||
		!strings.Contains(src, `"`+p.shop.ID+`"`) {
		t.Errorf("%s\n%s", before, src)
	}
	mustRun(t, "lint", p.site.Dir)
	l := p.one("list", ExitOK)
	if l.State != project.LinkCurrent || !l.Resolves || l.OtherProject != p.shop.ID || l.OtherName != "shop" ||
		l.Item != runItem || !slices.Equal(l.ItemNames, []string{"run"}) || l.Checked.Version != "0.1.0" ||
		l.Checked.Commit != shopHead || l.VersionsBehind == nil || *l.VersionsBehind != 0 {
		t.Errorf("%+v", l)
	}
	// A second link goes into the requires that is there.
	mustRun(t, "link", "add", "--pin", "--project", "site", "app.linked", p.shop.ID, stopItem)
	mustRun(t, "link", "add", "app.user", "shop", "run")
	mustRun(t, "lint", p.site.Dir)
	if r, _ := p.report("list", ExitOK); len(r.Links) != 3 {
		t.Errorf("%+v", r.Links)
	}

	head := p.head()
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"app.linked", "shop", "run"}, "already links"},
		{[]string{"app.second", "site", "run"}, "is this one"},
		{[]string{"app.second", "shop", "nothing"}, "no exposed item"},
		{[]string{"app.second", "nowhere", "run"}, "no project"},
	} {
		code, _, errw := run(append([]string{"link", "add"}, c.args...)...)
		if code == ExitOK || !strings.Contains(errw, c.says) {
			t.Errorf("%v: exit %d %q", c.args, code, errw)
		}
	}
	// An item with no ID cannot be linked.
	replaceIn(t, p.api, `"id": "`+stopItem+`",`, "")
	commitAll(t, p.shop)
	if code, _, errw := run("link", "add", "app.second", "shop", "stop"); code == ExitOK || !strings.Contains(errw, "forma id --expose stop") {
		t.Errorf("exit %d %q", code, errw)
	}
	if p.head() != head {
		t.Error("a refused command made a commit")
	}
}

func TestLinkAddRefusesUncommittedEdits(t *testing.T) {
	p := newLinkPair(t)
	replaceIn(t, p.linked, `"name": "linked"`, `"name": "linked", "intent": "mine"`)
	before, head := readFile(t, p.linked), p.head()
	code, _, errw := run("link", "add", "app.linked", "shop", "run")
	if code == ExitOK || !strings.Contains(errw, "not committed") {
		t.Errorf("exit %d %q", code, errw)
	}
	if readFile(t, p.linked) != before || p.head() != head {
		t.Error("something was written")
	}
}

func TestLinkFollowing(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	base, src, head := p.base(), readFile(t, p.linked), p.head()

	// Another item and the version change: the record is not touched.
	p.promise(stopItem, "one", "two")
	p.release("0.2.0")
	l := p.one("check", ExitOK)
	if l.State != project.LinkCurrent || *l.VersionsBehind != 1 || *l.Versions[0].ChangesItem {
		t.Errorf("%+v", l)
	}
	if readFile(t, p.linked) != src || p.head() != head || p.stale(base) != "" {
		t.Error("an unchanged item moved the record", p.stale(base))
	}

	p.promise(runItem, "one", "two")
	p.release("0.3.0")
	if l := p.one("list", ExitOK); l.State != project.LinkChanged || p.head() != head {
		t.Errorf("list: %+v", l)
	}
	r, _ := p.report("check", ExitOK)
	l = r.Links[0]
	if l.State != project.LinkMoved || l.Was == nil || l.Was.Version != "0.1.0" || l.Checked.Version != "0.3.0" ||
		l.Checked.Commit != gitOut(t, p.shop.Dir, "rev-parse", "HEAD") || r.Commit != p.head() || r.Commit == head {
		t.Errorf("%+v %+v", r, l)
	}
	if got := p.committed(); !slices.Equal(got, []string{p.rel(p.linked)}) {
		t.Error(got)
	}
	// Only the two values of the record differ.
	want := strings.Replace(strings.Replace(src, l.Was.Commit, l.Checked.Commit, 1), `"0.1.0"`, `"0.3.0"`, 1)
	if got := readFile(t, p.linked); got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	if got := p.stale(base); got != staleByLinked {
		t.Errorf("stale: %q", got)
	}
	if l := p.one("check", ExitOK); l.State != project.LinkCurrent || p.head() != r.Commit {
		t.Errorf("%+v", l)
	}
}

func TestLinkPinned(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "--pin", "app.linked", "shop", "run")
	base, src, head := p.base(), readFile(t, p.linked), p.head()
	p.promise(stopItem, "one", "two")
	p.release("0.2.0")
	p.promise(runItem, "one", "two")
	p.release("0.3.0")
	p.promise(stopItem, "two", "three")
	p.release("0.4.0")

	for _, command := range []string{"list", "check"} {
		l := p.one(command, ExitOK)
		var changing []string
		for _, v := range l.Versions {
			if *v.ChangesItem {
				changing = append(changing, v.Version)
			}
		}
		if l.State != project.LinkChanged || !l.Resolves || *l.VersionsBehind != 3 || len(l.Versions) != 3 ||
			!slices.Equal(changing, []string{"0.3.0"}) || l.Checked.Version != "0.1.0" {
			t.Errorf("%s: %+v %v", command, l, changing)
		}
	}
	if out := mustRun(t, "link", "list"); !strings.Contains(out, "3 versions behind; changing the item: 0.3.0") {
		t.Error(out)
	}
	if readFile(t, p.linked) != src || p.head() != head || p.stale(base) != "" {
		t.Error("a pinned link was written", p.stale(base))
	}

	out := mustRun(t, "link", "move", "app.linked", "run")
	if !strings.Contains(out, "moved") || !strings.Contains(out, "checked at version 0.4.0") {
		t.Error(out)
	}
	if got := p.committed(); !slices.Equal(got, []string{p.rel(p.linked)}) || p.stale(base) != staleByLinked {
		t.Error(got, p.stale(base))
	}
	head = p.head()
	if out := mustRun(t, "link", "move", "app.linked", runItem); !strings.Contains(out, "nothing changed") || p.head() != head {
		t.Error(out)
	}
	if code, _, errw := run("link", "move", "app.linked", "stop"); code == ExitOK || !strings.Contains(errw, "no link") {
		t.Errorf("exit %d %q", code, errw)
	}
}

func TestLinkAfterRenames(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	src := readFile(t, p.linked)

	// The node and the project: the item is the same, so nothing is written.
	replaceIn(t, p.api, `"name": "api"`, `"name": "service"`)
	replaceIn(t, filepath.Join(p.shop.Dir, "project.json"), `"name": "shop"`, `"name": "store"`)
	commitAll(t, p.shop)
	l := p.one("check", ExitOK)
	if l.State != project.LinkCurrent || l.OtherName != "store" || readFile(t, p.linked) != src {
		t.Errorf("%+v", l)
	}

	// The item: the link holds, and its contract has other names.
	replaceIn(t, p.api, `"run"`, `"start"`)
	commitAll(t, p.shop)
	l = p.one("check", ExitOK)
	if l.State != project.LinkMoved || !l.Resolves || !slices.Equal(l.ItemNames, []string{"start"}) || l.Item != runItem {
		t.Errorf("%+v", l)
	}
}

func TestLinkBrokenAndUnresolved(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	base, src, head := p.base(), readFile(t, p.linked), p.head()
	untouched := func() {
		t.Helper()
		if readFile(t, p.linked) != src || p.head() != head || p.stale(base) != "" {
			t.Error("the record was written")
		}
	}

	replaceIn(t, p.api, runItem, "EXP-01a2a585-0d90-7689-9a19-bf85a08178b3")
	commitAll(t, p.shop)
	r, errw := p.report("check", ExitProblems)
	if l := r.Links[0]; l.State != project.LinkBroken || l.Resolves || !slices.Equal(l.ItemNames, []string{"run"}) ||
		!strings.Contains(errw, "a link is broken") {
		t.Errorf("%+v %q", l, errw)
	}
	p.one("list", ExitOK)
	if code, _, errw := run("link", "move", "app.linked", "run"); code == ExitOK || !strings.Contains(errw, "broken") {
		t.Errorf("exit %d %q", code, errw)
	}
	untouched()

	if err := os.Rename(p.shop.Dir, filepath.Join(t.TempDir(), "gone")); err != nil {
		t.Fatal(err)
	}
	l := p.one("check", ExitOK)
	if l.State != project.LinkUnresolved || l.Resolves || l.VersionsBehind != nil || l.OtherName != "" ||
		!strings.Contains(l.Problem, "no project of this machine") {
		t.Errorf("%+v", l)
	}
	if code, _, errw := run("link", "move", "app.linked", runItem); code == ExitOK || !strings.Contains(errw, "unresolved") {
		t.Errorf("exit %d %q", code, errw)
	}
	mustRun(t, "lint", p.site.Dir)
	untouched()
}

func TestLinkUncommittedProvider(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	src, head := readFile(t, p.linked), p.head()
	p.promise(runItem, "one", "two")
	l := p.one("check", ExitOK)
	if l.State != project.LinkCurrent || !l.Uncommitted || readFile(t, p.linked) != src || p.head() != head {
		t.Errorf("%+v", l)
	}
	if out := mustRun(t, "link", "list"); !strings.Contains(out, "shop has changes that are not committed") {
		t.Error(out)
	}
}

// Records of several files move in one commit; a file that holds a person's
// edit is left as it is.
func TestLinkUncommittedConsumer(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	mustRun(t, "link", "add", "app.linked", "shop", "stop")
	mustRun(t, "link", "add", "app.second", "shop", "run")
	p.promise(runItem, "one", "two")
	p.promise(stopItem, "one", "two")
	p.release("0.2.0")

	replaceIn(t, p.second, `"name": "second"`, `"name": "second", "intent": "mine"`)
	gitOut(t, p.site.Dir, "add", "-A") // staged counts too
	mine := readFile(t, p.second)
	start := p.head()
	r, errw := p.report("check", ExitProblems)
	var states []string
	for _, l := range r.Links {
		states = append(states, l.State)
		if (l.Refused != "") != (l.NodeName == "app.second") {
			t.Errorf("%+v", l)
		}
	}
	slices.Sort(states)
	if !slices.Equal(states, []string{"changed", "moved", "moved"}) || !strings.Contains(errw, "not committed") {
		t.Error(states, errw)
	}
	if got := p.committed(); !slices.Equal(got, []string{p.rel(p.linked)}) {
		t.Error(got)
	}
	if n := gitOut(t, p.site.Dir, "rev-list", "--count", start+"..HEAD"); n != "1" {
		t.Error("commits", n)
	}
	if readFile(t, p.second) != mine || gitOut(t, p.site.Dir, "diff", "--cached", "--name-only") != p.rel(p.second) {
		t.Error("the person's edit changed")
	}
	if code, _, errw := run("link", "move", "app.second", "run"); code == ExitOK || !strings.Contains(errw, "not committed") {
		t.Errorf("exit %d %q", code, errw)
	}
}

func TestLinkRewrittenHistory(t *testing.T) {
	for _, pruned := range []bool{false, true} {
		t.Run(map[bool]string{false: "left behind", true: "gone"}[pruned], func(t *testing.T) {
			p := newLinkPair(t)
			before := gitOut(t, p.shop.Dir, "rev-parse", "HEAD")
			p.promise(stopItem, "one", "two")
			commitAll(t, p.shop)
			mustRun(t, "link", "add", "app.linked", "shop", "run")
			src, head := readFile(t, p.linked), p.head()
			gitOut(t, p.shop.Dir, "reset", "--quiet", "--hard", before)
			p.promise(runItem, "one", "two")
			commitAll(t, p.shop)
			if pruned {
				gitOut(t, p.shop.Dir, "reflog", "expire", "--expire=now", "--all")
				gitOut(t, p.shop.Dir, "gc", "--quiet", "--prune=now")
			}
			l := p.one("check", ExitOK)
			if l.State != project.LinkUnresolved || l.Resolves || l.VersionsBehind != nil ||
				!strings.Contains(l.Problem, "no such commit") || readFile(t, p.linked) != src || p.head() != head {
				t.Errorf("%+v", l)
			}
			// Moving on purpose records the latest commit.
			mustRun(t, "link", "move", "app.linked", "run")
			if l := p.one("check", ExitOK); l.State != project.LinkCurrent {
				t.Errorf("%+v", l)
			}
		})
	}
}
