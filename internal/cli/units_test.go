package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/testutil"
)

const (
	modelID   = "DM-01a27f54-e1bd-77ff-b96b-000000000001"
	searchID  = "LIB-01a27f54-e1bd-7800-a951-000000000002"
	loansID   = "SVC-01a27f54-f150-72c7-b4e4-000000000003"
	featureID = "FEAT-01a27f54-f150-72c8-a144-000000000004"
)

// addDesignNode writes a node of the project's graph, a child of its product.
func addDesignNode(t *testing.T, p project.Project, id, kind, name, more string) {
	t.Helper()
	products, err := filepath.Glob(filepath.Join(p.Dir, "graph", "PROD-*"))
	if err != nil || len(products) != 1 {
		t.Fatal(products, err)
	}
	dir := filepath.Join(p.Dir, "graph", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprintf(`{"forma":"node","version":1,"id":%q,"kind":%q,"name":%q`, id, kind, name)
	switch kind {
	case "question":
		head += fmt.Sprintf(`,"parent":%q,"intent":"It asks.","files":[],"undo":"cheap"`, filepath.Base(products[0]))
	case "feature":
		head += fmt.Sprintf(`,"parent":%q,"intent":"It is %s.","files":[]`, filepath.Base(products[0]), name)
	default:
		head += fmt.Sprintf(`,"parent":%q,"intent":"It is %s.","files":[],"pattern":{"name":"plain","version":"1"}`, filepath.Base(products[0]), name)
	}
	if err := os.WriteFile(filepath.Join(dir, "node.json"), []byte(head+more+"}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// designProject is a project of one repository with three units: search
// requires model and loans requires search, and a feature lands on search and
// loans.
func designProject(t *testing.T) (project.Project, string) {
	t.Helper()
	h, _ := projectSetup(t)
	code := filepath.Join(realDir(t), "desk")
	gitIn(t, realDir(t), "init", "-q", code)
	gitIn(t, code, "commit", "-qm", "start", "--allow-empty")
	p, err := h.Create(code, "desk", "")
	if err != nil {
		t.Fatal(err)
	}
	node := func(id, kind, name, more string) {
		t.Helper()
		addDesignNode(t, p, id, kind, name, more)
	}
	node(modelID, "data-model", "model", ",\"exposes\":[{\"names\":[\"Book\"]}],\"invariants\":[\"`test -f model.txt` succeeds\"]")
	node(searchID, "library", "search", `,"requires":[{"node":"`+modelID+`","uses":[{"name":"Book"}]}],"exposes":[{"names":["find"]}],"invariants":["Search never writes."]`)
	node(loansID, "service", "loans", `,"requires":[{"node":"`+searchID+`","uses":[{"name":"find"}]}],"exposes":[{"names":["lend"]}]`)
	node(featureID, "feature", "borrow", `,"audience":"product","requires":[{"node":"`+searchID+`","uses":[{"name":"find"}]},{"node":"`+loansID+`","uses":[{"name":"lend"}]}],"accept":[{"name":"A loan is made.","given":["a book"],"when":["it is borrowed"],"then":["there is a loan"]}]`)
	if exit, out, errs := run("lint", p.Dir); exit != ExitOK {
		t.Fatalf("lint: %s%s", out, errs)
	}
	gitIn(t, p.Dir, "add", "-A")
	gitIn(t, p.Dir, "commit", "-qm", "graph")
	return p, code
}

func unitNamed(t *testing.T, a unitsReport, name string) unitsUnit {
	t.Helper()
	for _, u := range a.Units {
		if u.Unit.Unit == name {
			return u
		}
	}
	t.Fatalf("no unit %s", name)
	return unitsUnit{}
}

// states is each unit and how it stands, in the order of the answer.
func states(a unitsReport) string {
	var out []string
	for _, u := range a.Units {
		out = append(out, u.Unit.Unit+" "+u.Built.State)
	}
	return strings.Join(out, ", ")
}

// A commitOf is one unit's commit as a builder writes it: files written, and
// those with no content removed, on a branch made at base when there is none.
type commitOf struct {
	branch, base string // of a branch that is not there yet; base "" is HEAD
	files        map[string]string
	read         []string
	findings     []string // of a commit that answers findings of a review
}

// commitUnit commits a unit of the project as a builder does, and returns the
// commit. The checkout is not touched.
func commitUnit(t *testing.T, p project.Project, code, name string, c commitOf) string {
	t.Helper()
	u := unitNamed(t, unitsAnswer(t, p.ID), name)
	work := filepath.Join(t.TempDir(), "w")
	base := c.base
	if gitIn(t, code, "for-each-ref", "refs/heads/"+c.branch) != "" {
		base = c.branch
	} else if base == "" {
		base = "HEAD"
	}
	gitIn(t, code, "worktree", "add", "-q", "--detach", work, base)
	for file, content := range c.files {
		if content == "" {
			gitIn(t, work, "rm", "-q", file)
		} else {
			testutil.Write(t, work, map[string]string{file: content})
		}
	}
	gitIn(t, work, "add", "-A")
	message := "Build: " + name + "\n\nForma-Unit: " + u.ID + "\nForma-Key: " + u.Key +
		"\nForma-Tree: " + strings.TrimSpace(gitIn(t, work, "write-tree")) + "\n"
	for _, e := range u.Evals {
		status := "pass"
		if e.Method == "skip" {
			status = "skip"
		}
		message += "Forma-Eval: " + e.ID + " " + status + "\n"
	}
	for _, file := range c.read {
		message += "Forma-Judged: " + strconv.Quote(file) + "\n"
	}
	for _, finding := range c.findings {
		message += "Forma-Finding: " + strconv.Quote(finding) + "\n"
	}
	gitIn(t, work, "commit", "-q", "--allow-empty", "-m", message)
	made := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, code, "update-ref", "refs/heads/"+c.branch, made)
	gitIn(t, code, "worktree", "remove", "--force", work)
	return made
}

// refusedUnits runs forma units, which must refuse with this kind.
func refusedUnits(t *testing.T, kind string, args ...string) string {
	t.Helper()
	code, out, errs := run(append([]string{"units"}, args...)...)
	var answer unitsRefused
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("units %v: %d %v %s %s", args, code, err, out, errs)
	}
	if code != ExitProblems || answer.Forma != "units" || answer.Version != 1 || answer.Refused != kind || answer.Why == "" {
		t.Fatalf("units %v: %d %+v, want a refusal of kind %s", args, code, answer, kind)
	}
	return answer.Why
}

func TestUnitsSelectsANodeAndWhatItRequires(t *testing.T) {
	p, _ := designProject(t)
	for node, want := range map[string]string{
		"": "model search loans", "model": "model", "search": "model search", "borrow": "model search loans", "desk": "model search loans",
		searchID: "model search",
	} {
		args := []string{p.ID}
		if node != "" {
			args = []string{"--node", node, p.Name}
		}
		a := unitsAnswer(t, args...)
		if got := strings.Join(a.Selected, " "); got != want {
			t.Errorf("--node %q: %q, want %q", node, got, want)
		}
		if got := states(a); got != "model never, search never, loans never" {
			t.Errorf("--node %q: all units are listed: %s", node, got)
		}
	}
}

func TestUnitsGivesTheSpecOfTheUnitNamed(t *testing.T) {
	p, _ := designProject(t)
	a := unitsAnswer(t, "--spec", "loans", "--spec", "model", p.ID)
	for _, u := range a.Units {
		if has := strings.HasPrefix(u.Spec, "# "+u.Unit.Unit+"\n"); has != (u.Unit.Unit != "search") || !has && u.Spec != "" {
			t.Errorf("%s: %q", u.Unit.Unit, u.Spec)
		}
	}
	if code, out, errs := run("units", "--spec", "model", "--spec", "nothing", p.ID); code != ExitUsage || out != "" || !strings.Contains(errs, "no unit") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
}

func TestUnitsWritesNothing(t *testing.T) {
	p, code := designProject(t)
	before := gitIn(t, p.Dir, "status", "--porcelain", "--ignored", "--untracked-files=all")
	refs := gitIn(t, code, "for-each-ref")
	a := unitsAnswer(t, p.ID)
	if !a.Committed || a.Results != nil || a.Project != (unitsProject{p.ID, "desk", p.Dir}) {
		t.Fatalf("%+v", a)
	}
	r := a.Repositories[0]
	head := strings.TrimSpace(gitIn(t, code, "rev-parse", "HEAD"))
	if r != (unitsRepository{Name: "desk", Path: code, Head: head, Base: head}) {
		t.Fatalf("%+v", r)
	}
	if after := gitIn(t, p.Dir, "status", "--porcelain", "--ignored", "--untracked-files=all"); after != before {
		t.Errorf("the project folder changed: %q", after)
	}
	if gitIn(t, code, "for-each-ref") != refs || gitIn(t, code, "status", "--porcelain", "--ignored") != "" {
		t.Error("the repository changed")
	}

	testutil.Write(t, p.Dir, map[string]string{"graph/note.txt": "x\n"})
	if unitsAnswer(t, p.ID).Committed {
		t.Error("a graph with a file that is not committed is said to be committed")
	}
}

func TestUnitsReadsWhatIsBuiltFromTheCommits(t *testing.T) {
	p, code := designProject(t)
	head := strings.TrimSpace(gitIn(t, code, "rev-parse", "HEAD"))
	first := commitUnit(t, p, code, "model", commitOf{branch: "forma/build-1", files: map[string]string{"model.txt": "model\n"},
		read: []string{"model.txt", "a \"b\".txt"}})

	a := unitsAnswer(t, p.ID)
	if got := states(a); got != "model built, search never, loans never" {
		t.Fatal(got)
	}
	built := unitNamed(t, a, "model").Built
	if built.Commit != first || built.Amended || !slices.Equal(built.Files, []string{"model.txt"}) ||
		!slices.Equal(built.Read, []string{"model.txt", "a \"b\".txt"}) || len(built.Undone) != 0 ||
		len(built.Results) != 1 || built.Results[0].ID != modelID+":invariant:1" || built.Results[0].Status != "pass" {
		t.Fatalf("%+v", built)
	}
	r := a.Repositories[0]
	if r.Head != head || r.Base != first || r.From != "forma/build-1" || r.Left != "" || r.Last != 1 {
		t.Fatalf("%+v", r)
	}

	// From a commit the person names, not the one a build would start from.
	if got := states(unitsAnswer(t, "--at", "desk="+head, p.ID)); got != "model never, search never, loans never" {
		t.Fatalf("at the start: %s", got)
	}
	gitIn(t, code, "branch", "-q", "elsewhere", first)
	// A branch the checkout has moved past is not gone on from, and said so.
	gitIn(t, code, "commit", "-qm", "mine", "--allow-empty")
	a = unitsAnswer(t, p.ID)
	r = a.Repositories[0]
	if r.From != "" || r.Left != "forma/build-1" || r.Base != r.Head || states(a) != "model never, search never, loans never" {
		t.Fatalf("moved: %+v %s", r, states(a))
	}
	if got := states(unitsAnswer(t, "--at", "desk=elsewhere", p.ID)); got != "model built, search never, loans never" {
		t.Fatalf("at a branch: %s", got)
	}
	why := refusedUnits(t, "repositories", "--at", "desk=nothing", p.ID)
	if !strings.Contains(why, "desk has no commit nothing") {
		t.Fatal(why)
	}
}

func TestUnitsAmendedUndoneAndChanged(t *testing.T) {
	p, code := designProject(t)
	made := commitUnit(t, p, code, "model", commitOf{branch: "forma/build-1", files: map[string]string{"model.txt": "model\n"}})
	gitIn(t, code, "merge", "-q", "--ff-only", "forma/build-1")

	// The message alone amended: the tree is the build's.
	gitIn(t, code, "commit", "-q", "--amend", "-m", gitIn(t, code, "log", "-1", "--format=%B")+"\nMore.\n")
	if b := unitNamed(t, unitsAnswer(t, p.ID), "model").Built; b.State != "built" || b.Amended || b.Commit == made {
		t.Fatalf("message amended: %+v", b)
	}
	testutil.Write(t, code, map[string]string{"model.txt": "mine\n"})
	gitIn(t, code, "commit", "-qa", "--amend", "--no-edit")
	if b := unitNamed(t, unitsAnswer(t, p.ID), "model").Built; b.State != "built" || !b.Amended {
		t.Fatalf("files amended: %+v", b)
	}

	// Its code removed.
	gitIn(t, code, "rm", "-q", "model.txt")
	gitIn(t, code, "commit", "-qm", "remove")
	b := unitNamed(t, unitsAnswer(t, p.ID), "model").Built
	if b.State != "undone" || !slices.Equal(b.Undone, []string{"model.txt"}) {
		t.Fatalf("removed: %+v", b)
	}

	// Built again, then the graph says another thing of it.
	commitUnit(t, p, code, "model", commitOf{branch: "forma/build-2", files: map[string]string{"model.txt": "model\n"}})
	commitUnit(t, p, code, "search", commitOf{branch: "forma/build-2", files: map[string]string{"search.txt": "find\n"}})
	if got := states(unitsAnswer(t, p.ID)); got != "model built, search built, loans never" {
		t.Fatal(got)
	}
	node := filepath.Join(p.Dir, "graph", modelID, "node.json")
	src := readFile(t, node)
	if err := os.WriteFile(node, []byte(strings.Replace(src, "It is model.", "It holds books.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	a := unitsAnswer(t, p.ID)
	// What requires it is built on the changed unit, so it changed too.
	if got := states(a); got != "model changed, search changed, loans never" {
		t.Fatal(got)
	}
	if b := unitNamed(t, a, "model").Built; b.Commit == "" {
		t.Fatalf("changed: %+v", b)
	}
}

// A commit that answers a finding of a review is a commit of the unit like any
// other: the unit is the newest one, and its Forma-Finding lines are skipped.
func TestUnitsReadsAFixCommitAsTheUnit(t *testing.T) {
	p, code := designProject(t)
	first := commitUnit(t, p, code, "search", commitOf{branch: "forma/build-1",
		files: map[string]string{"search.txt": "find\n"}, read: []string{"search.txt"}})
	fix := commitUnit(t, p, code, "search", commitOf{branch: "forma/build-1",
		files: map[string]string{"empty.txt": "nothing\n"}, read: []string{"empty.txt", "search.txt"},
		findings: []string{`find returns "nothing" for an empty shelf`, "find\nForma-Key: other"}})

	with := mustRun(t, "units", p.ID)
	u := unitNamed(t, unitsAnswer(t, p.ID), "search")
	b := u.Built
	if b.State != "built" || b.Commit != fix || fix == first || b.Amended ||
		!slices.Equal(b.Files, []string{"empty.txt", "search.txt"}) ||
		!slices.Equal(b.Read, []string{"empty.txt", "search.txt"}) || len(b.Undone) != 0 {
		t.Fatalf("%+v", b)
	}
	var evals, results []string
	for _, e := range u.Evals {
		evals = append(evals, e.ID)
	}
	for _, r := range b.Results {
		results = append(results, r.ID)
	}
	if len(evals) < 2 || !slices.Equal(results, evals) {
		t.Fatalf("results of %v, evals %v", results, evals)
	}

	// The same commit without the lines: the answer differs in its hash alone.
	message, _, found := strings.Cut(gitIn(t, code, "log", "-1", "--format=%B", fix), "Forma-Finding: ")
	if !found {
		t.Fatal("the fix commit has no Forma-Finding line")
	}
	plain := strings.TrimSpace(gitIn(t, code, "commit-tree", fix+"^{tree}", "-p", first, "-m", message))
	gitIn(t, code, "update-ref", "refs/heads/forma/build-1", plain)
	if without := mustRun(t, "units", p.ID); without != strings.ReplaceAll(with, fix, plain) {
		t.Errorf("the lines changed the answer:\n%s\nwithout them:\n%s", with, without)
	}
}

// secondRepository adds a repository to the project and places its units: all
// in desk but those named for two.
func secondRepository(t *testing.T, p project.Project, code string, two ...string) string {
	t.Helper()
	second := filepath.Join(filepath.Dir(code), "two")
	gitIn(t, filepath.Dir(code), "init", "-q", second)
	gitIn(t, second, "commit", "-qm", "start", "--allow-empty")
	h, err := project.DefaultHome()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Add(p.ID, second, "two"); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{modelID: "desk", searchID: "desk", loansID: "desk"}
	for _, id := range two {
		ids[id] = "two"
	}
	var places []string
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		places = append(places, `{"node":"`+id+`","repository":"`+ids[id]+`","path":"`+strings.ToLower(id[:3])+`/","language":"go"}`)
	}
	testutil.Write(t, p.Dir, map[string]string{"graph/placement.json": `{"forma":"placement","version":1,"places":[` + strings.Join(places, ",") + `]}`})
	gitIn(t, p.Dir, "add", "-A")
	gitIn(t, p.Dir, "commit", "-qm", "placed")
	return second
}

func TestUnitsOfSeveralRepositories(t *testing.T) {
	p, code := designProject(t)
	second := secondRepository(t, p, code, loansID)
	commitUnit(t, p, code, "model", commitOf{branch: "forma/build-1", files: map[string]string{"model.txt": "model\n"}})
	commitUnit(t, p, second, "loans", commitOf{branch: "forma/build-3", files: map[string]string{"loans.txt": "lend\n"}})
	a := unitsAnswer(t, p.ID)
	if got := states(a); got != "model built, search never, loans built" {
		t.Fatal(got)
	}
	if len(a.Repositories) != 2 || a.Repositories[0].Last != 1 || a.Repositories[1].Last != 3 || a.Repositories[1].Path != second {
		t.Fatalf("%+v", a.Repositories)
	}
	start := strings.TrimSpace(gitIn(t, second, "rev-parse", "HEAD"))
	if got := states(unitsAnswer(t, "--at", "two="+start, "--at", "desk=HEAD", p.ID)); got != "model never, search never, loans never" {
		t.Fatalf("at both starts: %s", got)
	}

	// A repository that is not on this machine is not a refusal.
	if err := os.RemoveAll(second); err != nil {
		t.Fatal(err)
	}
	a = unitsAnswer(t, p.ID)
	if r := a.Repositories[1]; r != (unitsRepository{Name: "two"}) || states(a) != "model built, search never, loans unknown" {
		t.Fatalf("%+v %s", r, states(a))
	}
	refusedUnits(t, "repositories", "--at", "two=HEAD", p.ID)
}

func TestUnitsRefusals(t *testing.T) {
	p, _ := designProject(t)
	for _, args := range [][]string{
		{}, {"nothing"}, {"--at", "desk", p.ID}, {"--at", "other=HEAD", p.ID}, {"--at", "desk=HEAD", "--at", "desk=HEAD", p.ID},
		{"--at", "desk=-x", p.ID}, {p.ID, "more"},
	} {
		if exit, out, errs := run(append([]string{"units"}, args...)...); exit != ExitUsage || out != "" || errs == "" {
			t.Errorf("units %v: %d %q %q", args, exit, out, errs)
		}
	}
	refusedUnits(t, "node", "--node", "nothing", p.ID)
	refusedUnits(t, "repositories", "--at", "desk=nothing", p.ID)
	addDesignNode(t, p, "Q-01a27f54-f150-72c9-a144-000000000005", "question", "which",
		`,"status":"open","about":["`+searchID+`"],"options":["a","b"]`)
	if why := refusedUnits(t, "node", "--node", "which", p.ID); !strings.Contains(why, "has no unit") {
		t.Fatal(why)
	}

	// A cycle of requires lines.
	model := filepath.Join(p.Dir, "graph", modelID, "node.json")
	src := readFile(t, model)
	cycle := strings.Replace(src, `"files":[]`, `"files":[],"requires":[{"node":"`+loansID+`","uses":[{"name":"lend"}]}]`, 1)
	if err := os.WriteFile(model, []byte(cycle), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := refusedUnits(t, "plan", p.ID); !strings.Contains(why, "cycle") {
		t.Fatal(why)
	}

	// A graph with errors.
	if err := os.WriteFile(model, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	refusedUnits(t, "graph", p.ID)
}

func TestUnitsWithDamagedResults(t *testing.T) {
	p, _ := designProject(t)
	testutil.Write(t, p.Dir, map[string]string{".forma/results.json": "{"})
	code, out, errs := run("units", p.ID)
	if code != ExitOK || !strings.Contains(out, `"results": null`) || !strings.Contains(errs, "is damaged") {
		t.Fatalf("%d %q", code, errs)
	}
}

// A change that was put back counts as much as a file that was removed.
func TestUnitsRevertedCodeIsUndone(t *testing.T) {
	p, code := designProject(t)
	testutil.Write(t, code, map[string]string{"shared.txt": "before\n"})
	gitIn(t, code, "add", "-A")
	gitIn(t, code, "commit", "-qm", "before")
	commitUnit(t, p, code, "model", commitOf{branch: "forma/build-1", files: map[string]string{"shared.txt": "model\n"}})
	gitIn(t, code, "merge", "-q", "--ff-only", "forma/build-1")
	testutil.Write(t, code, map[string]string{"shared.txt": "before\n"})
	gitIn(t, code, "commit", "-qam", "back")
	if b := unitNamed(t, unitsAnswer(t, p.ID), "model").Built; b.State != "undone" || !slices.Equal(b.Undone, []string{"shared.txt"}) {
		t.Fatalf("%+v", b)
	}
}

// What an earlier build of a unit wrote is still the unit's, and what a person
// removed before the unit was built again is not missed for good.
func TestUnitsNoticesCodeOfAnEarlierBuild(t *testing.T) {
	p, code := designProject(t)
	build := func(branch string, files map[string]string) {
		t.Helper()
		commitUnit(t, p, code, "model", commitOf{branch: branch, files: files})
		gitIn(t, code, "merge", "-q", "--ff-only", branch)
	}
	remove := func(file string) {
		t.Helper()
		gitIn(t, code, "rm", "-q", file)
		gitIn(t, code, "commit", "-qm", "remove "+file)
	}
	model := func() unitState { return unitNamed(t, unitsAnswer(t, p.ID), "model").Built }

	build("forma/build-1", map[string]string{"model.txt": "model\n"})
	build("forma/build-2", map[string]string{"notes.txt": "n\n"})
	if b := model(); b.State != "built" || !slices.Equal(b.Files, []string{"notes.txt", "model.txt"}) {
		t.Fatalf("both builds: %+v", b)
	}
	remove("model.txt")
	if b := model(); b.State != "undone" || !slices.Equal(b.Undone, []string{"model.txt"}) {
		t.Fatalf("a file of the first build: %+v", b)
	}
	build("forma/build-3", map[string]string{"model.txt": "model\n"})
	remove("notes.txt")
	build("forma/build-4", map[string]string{"model.txt": "model\nagain\n"})
	if b := model(); b.State != "built" {
		t.Fatalf("built again for good: %+v", b)
	}
}

// An accept line of a feature on units in two repositories is run by no build,
// whether it names a command or not.
func TestUnitsAcceptLineAcrossRepositories(t *testing.T) {
	for _, line := range []string{"`test -f model.txt` succeeds", "The two work together."} {
		p, code := designProject(t)
		addDesignNode(t, p, "LIB-01a27f54-f150-72ca-a144-000000000006", "library", "shelf", `,"exposes":[{"names":["put"]}]`)
		addDesignNode(t, p, "FEAT-01a27f54-f150-72cc-a144-000000000008", "feature", "both",
			`,"audience":"product","requires":[{"node":"`+modelID+`","uses":[{"name":"Book"}]},{"node":"LIB-01a27f54-f150-72ca-a144-000000000006","uses":[{"name":"put"}]}],`+
				`"accept":[{"name":"Both.","given":["a"],"when":["b"],"then":["`+line+`"]}]`)
		secondRepository(t, p, code, "LIB-01a27f54-f150-72ca-a144-000000000006")
		found := 0
		for _, u := range unitsAnswer(t, p.ID).Units {
			for _, e := range slices.Concat(u.Evals, u.Shared) {
				if e.Node == "FEAT-01a27f54-f150-72cc-a144-000000000008" {
					found++
					if e.Method != "skip" || len(e.Commands) != 0 || len(e.Needs) != 0 || !strings.Contains(e.Why, "more than one repository") {
						t.Errorf("%s: %+v", line, e)
					}
				}
			}
		}
		if found == 0 {
			t.Error("the accept line is in no unit")
		}
	}
}

// Build branches are numbered over all repositories of a project, so one that
// holds no unit and has nothing checked out still says its highest number.
func TestUnitsRepositoryThatNoUnitNeeds(t *testing.T) {
	p, code := designProject(t)
	second := secondRepository(t, p, code)
	// Its first commit has the trailer of a unit, and is not read.
	gitIn(t, second, "commit", "-q", "--amend", "--allow-empty", "-m", "start\n\nForma-Unit: "+modelID)
	gitIn(t, second, "branch", "forma/build-7")
	read := func() unitsRepository {
		t.Helper()
		exit, out, errs := run("units", p.ID)
		if exit != ExitOK || errs != "" {
			t.Fatalf("%d %s %s", exit, out, errs)
		}
		return unitsAnswer(t, p.ID).Repositories[1]
	}
	if r := read(); r.Problem != "" || r.Head == "" || r.Base != r.Head || r.Last != 7 {
		t.Fatalf("%+v", r)
	}
	gitIn(t, second, "symbolic-ref", "HEAD", "refs/heads/none")
	if r := read(); r != (unitsRepository{Name: "two", Path: second, Last: 7, Problem: "it has no commit to build from"}) {
		t.Fatalf("%+v", r)
	}
	// Only a commit that is named and not found is refused.
	refusedUnits(t, "repositories", "--at", "two=HEAD", p.ID)
	if r := unitsAnswer(t, "--at", "two=forma/build-7", p.ID).Repositories[1]; r.Problem == "" {
		t.Fatalf("%+v", r)
	}
}

// A repository that cannot be built from refuses nothing: its units are not
// said to be built or never built, and the others are read.
func TestUnitsOfARepositoryThatCannotBeReadAreUnknown(t *testing.T) {
	p, code := designProject(t)
	second := secondRepository(t, p, code, loansID)
	commitUnit(t, p, code, "model", commitOf{branch: "forma/build-1", files: map[string]string{"model.txt": "model\n"}})
	commitUnit(t, p, second, "loans", commitOf{branch: "forma/build-2", files: map[string]string{"loans.txt": "lend\n"}})
	check := func(why string) {
		t.Helper()
		for _, args := range [][]string{{p.ID}, {"--node", "search", p.ID}, {"--at", "desk=HEAD", p.ID}} {
			a := unitsAnswer(t, args...)
			r := a.Repositories[1]
			if !strings.Contains(r.Problem, why) || strings.Contains(r.Problem, "\n") ||
				r != (unitsRepository{Name: "two", Path: second, Last: 2, Problem: r.Problem}) {
				t.Fatalf("%v: %+v", args, r)
			}
			if !strings.HasSuffix(states(a), "search never, loans unknown") {
				t.Fatalf("%v: %s", args, states(a))
			}
			if b := unitNamed(t, a, "loans").Built; b.Commit != "" || len(b.Files)+len(b.Results) != 0 {
				t.Fatalf("%+v", b)
			}
		}
	}
	// git fails to read it.
	head := strings.TrimSpace(gitIn(t, second, "rev-parse", "HEAD"))
	object := filepath.Join(second, ".git", "objects", head[:2], head[2:])
	kept := readFile(t, object)
	if err := os.Remove(object); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := os.WriteFile(object, []byte(kept), 0o444); err != nil {
		t.Fatal(err)
	}
	gitIn(t, second, "symbolic-ref", "HEAD", "refs/heads/none")
	check("no commit")
}

// A folder that is no repository has a problem. A project takes such a folder
// for one that is not here, so this is of one that changes under the command.
func TestUnitsReadsAFolderThatIsNoRepositoryAsAProblem(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	s, refused := readRepository(project.Repository{Name: "desk", Path: dir}, "", true)
	if refused != nil || !strings.Contains(s.Problem, "not a git repository") || s.records != nil {
		t.Fatalf("%+v %+v", refused, s)
	}
}

func TestUnitsOfAUnitThatIsPlacedNowhereAreUnknown(t *testing.T) {
	p, code := designProject(t)
	secondRepository(t, p, code)
	if err := os.Remove(filepath.Join(p.Dir, "graph", "placement.json")); err != nil {
		t.Fatal(err)
	}
	a := unitsAnswer(t, p.ID)
	if got := states(a); got != "model unknown, search unknown, loans unknown" || len(a.Selected) != 3 {
		t.Fatal(got, a.Selected)
	}
}

// A unit's commit that has no parent is compared with the empty tree.
func TestUnitsBuiltByACommitWithNoParent(t *testing.T) {
	p, code := designProject(t)
	made := commitUnit(t, p, code, "model", commitOf{branch: "forma/build-1", files: map[string]string{"model.txt": "model\n"}})
	root := strings.TrimSpace(gitIn(t, code, "commit-tree", made+"^{tree}", "-m", strings.TrimSpace(gitIn(t, code, "log", "-1", "--format=%B", made))))
	gitIn(t, code, "update-ref", "refs/heads/forma/build-1", root)
	gitIn(t, code, "reset", "-q", "--hard", root)
	if b := unitNamed(t, unitsAnswer(t, p.ID), "model").Built; b.State != "built" || b.Commit != root || !slices.Equal(b.Files, []string{"model.txt"}) {
		t.Fatalf("%+v", b)
	}
	gitIn(t, code, "rm", "-q", "model.txt")
	gitIn(t, code, "commit", "-qm", "remove")
	if b := unitNamed(t, unitsAnswer(t, p.ID), "model").Built; b.State != "undone" || !slices.Equal(b.Undone, []string{"model.txt"}) {
		t.Fatalf("%+v", b)
	}
}

// A shallow clone does not show all that was built: the parent it lacks is not
// taken for none, which would say a unit is built whose code is gone.
func TestUnitsShallowClone(t *testing.T) {
	p, code := designProject(t)
	build := func(branch string, files map[string]string) {
		t.Helper()
		commitUnit(t, p, code, "model", commitOf{branch: branch, files: files})
		gitIn(t, code, "merge", "-q", "--ff-only", branch)
	}
	build("forma/build-1", map[string]string{"model.txt": "model\n"})
	gitIn(t, code, "rm", "-q", "model.txt")
	gitIn(t, code, "commit", "-qm", "remove")
	build("forma/build-2", map[string]string{"notes.txt": "n\n"})

	full := code + "-full"
	if err := os.Rename(code, full); err != nil {
		t.Fatal(err)
	}
	// At depth 1 the clone ends at the unit's commit; at 2, below it.
	for _, depth := range []string{"1", "2"} {
		if err := os.RemoveAll(code); err != nil {
			t.Fatal(err)
		}
		gitIn(t, filepath.Dir(code), "clone", "-q", "--depth", depth, "file://"+full, code)
		for _, args := range [][]string{{p.ID}, {"--at", "desk=HEAD", p.ID}} {
			a := unitsAnswer(t, args...)
			r := a.Repositories[0]
			if !strings.Contains(r.Problem, "shallow") || r.Head+r.Base+r.From+r.Left != "" || r.Last != 0 && depth == "1" {
				t.Fatalf("depth %s: %+v", depth, r)
			}
			if got := states(a); got != "model unknown, search unknown, loans unknown" {
				t.Fatalf("depth %s: %s", depth, got)
			}
		}
	}
	gitIn(t, code, "fetch", "-q", "--unshallow")
	if got := states(unitsAnswer(t, p.ID)); got != "model built, search never, loans never" {
		t.Fatal(got)
	}
}
