package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/testutil"
)

const pooledID = "ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb29"

// changedEngine is the game engine example and a copy of it with a new library,
// a changed component and a new decision.
func changedEngine(t *testing.T) (dir, changed string) {
	t.Helper()
	dir = gameEngineCopy(t)
	changed = testutil.Copy(t, dir)
	addLibrary(t, changed)
	editNode(t, changed, "engine.math.vector", func(m map[string]any) {
		m["invariants"] = []any{"A zero vector has no direction."}
	})
	addNode(t, changed, pooledID, "decision", "pooled-storage", "engine",
		map[string]any{"status": "accepted", "about": []any{"@engine.ecs.storage"}}, "Storage is pooled.")
	return dir, changed
}

type proposeAnswer struct {
	ID, Name, Status, Undo, Why string
	Files                       []string
	Applies                     bool
	Report                      struct {
		Lint   struct{ Warnings []string }
		Impact impactReport
	}
}

func propose(t *testing.T, args ...string) (proposeAnswer, string) {
	t.Helper()
	code, out, errw := run(append([]string{"propose", "--json"}, args...)...)
	var a proposeAnswer
	if code != ExitOK {
		t.Fatalf("propose %v: exit %d %s", args, code, errw)
	}
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return a, errw
}

// design is the graph without its proposals and drops: what a person built.
func design(files map[string]string) map[string]string {
	out := map[string]string{}
	for p, b := range files {
		if !strings.HasPrefix(p, "PROP-") && !strings.HasPrefix(p, "DROP-") {
			out[p] = b
		}
	}
	return out
}

func recordOf(t *testing.T, dir, ref string) map[string]any {
	t.Helper()
	return queryJSON(t, dir, "record", ref)["records"].([]any)[0].(map[string]any)
}

// A proposal keeps the change and what it touches, marks its drop processed and
// changes nothing else. Accepting it applies all of it.
func TestProposeThenAccept(t *testing.T) {
	dir, changed := changedEngine(t)
	dropped(t, "--name", "talk", dir, writeText(t, "talk.md", "Zero has no direction.\n"))
	before := graphBytes(t, dir)
	base := testutil.Copy(t, dir)
	want := design(graphBytes(t, changed))

	why := writeText(t, "why.md", "Zero vectors were never described.\n")
	a, errw := propose(t, "--base", base, "--name", "zero", "--text", why, "--from", "talk", "--undo", "cheap", dir, changedWith(t, changed, before))
	if errw != "" || !a.Applies || a.Undo != "cheap" || a.Status != "open" || len(a.Files) != 4 {
		t.Fatalf("%+v %s", a, errw)
	}
	if got := a.Report.Impact.names(a.Report.Impact.Nodes.Added); !reflect.DeepEqual(got, []string{"engine.extra", "engine.pooled-storage"}) {
		t.Errorf("added: %v", got)
	}
	after := graphBytes(t, dir)
	if !reflect.DeepEqual(design(after), design(before)) {
		t.Error("proposing changed the design")
	}
	n, drop := nodeByPath(t, dir, "zero"), nodeByPath(t, dir, "talk")
	if drop.Manifest.Status != "processed" || n.Manifest.From != drop.ID || n.Manifest.Undo != "cheap" {
		t.Errorf("the drop is %s, the proposal is from %q", drop.Manifest.Status, n.Manifest.From)
	}
	if after[drop.ID+"/text.md"] != before[drop.ID+"/text.md"] {
		t.Error("the drop's text changed")
	}
	about := map[string]bool{}
	for _, id := range n.Manifest.About {
		about[id] = true
	}
	for _, path := range []string{"engine", "engine.math.vector", "engine.ecs.storage"} {
		if !about[idOf(t, dir, path)] {
			t.Errorf("the proposal is not about %s: %v", path, n.Manifest.About)
		}
	}
	if len(about) != 3 {
		t.Errorf("about %v", n.Manifest.About)
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("lint: %s", out)
	}
	r := recordOf(t, dir, "zero")
	change := r["change"].(map[string]any)
	if change["applies"] != true || len(change["files"].([]any)) != 4 || change["report"].(map[string]any)["impact"] == nil || r["undo"] != "cheap" {
		t.Errorf("the record: %v", r)
	}
	if rows := queryJSON(t, dir, "record")["records"].([]any); len(rows) != 2 {
		t.Errorf("the records a queue groups: %v", rows) // the example's own question and proposal
	}
	if rows := queryJSON(t, dir, "queue")["queue"].([]any); len(rows) != 3 {
		t.Errorf("the queue: %v", rows)
	}

	// a caller that was cut off asks again and gets the same proposal
	again, _ := propose(t, "--base", base, "--name", "zero", "--from", "talk", dir, changedWith(t, changed, before))
	if again.ID != a.ID || !reflect.DeepEqual(graphBytes(t, dir), after) {
		t.Errorf("asked again: %s, not %s", again.ID, a.ID)
	}

	code, out, errw := run("record", "--if-hash", r["hash"].(string), dir, "zero", "accepted")
	if code != ExitOK || !strings.Contains(out, "zero: open -> accepted") || !strings.Contains(out, "nodes added (2)") || !strings.Contains(out, "engine.math.vector") {
		t.Fatalf("accept: exit %d %s%s", code, out, errw)
	}
	if got := design(graphBytes(t, dir)); !reflect.DeepEqual(got, want) {
		t.Error("the design is not the changed copy")
	}
	if n := nodeByPath(t, dir, "zero"); n.Manifest.Status != "accepted" || !n.HasChange() {
		t.Errorf("the proposal is %s", n.Manifest.Status)
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("lint: %s", out)
	}
}

// changedWith is the changed copy with the drops and proposals of a graph, as a
// loop has them when it copies the whole graph.
func changedWith(t *testing.T, changed string, files map[string]string) string {
	t.Helper()
	dir := testutil.Copy(t, changed)
	for p, b := range files {
		if strings.HasPrefix(p, "DROP-") {
			testutil.Write(t, dir, map[string]string{"graph/" + p: b})
		}
	}
	return dir
}

func TestProposeThenReject(t *testing.T) {
	dir, changed := changedEngine(t)
	before := graphBytes(t, dir)
	a, _ := propose(t, dir, changed)
	if !strings.HasPrefix(a.Name, "change-") {
		t.Errorf("the name is %q", a.Name)
	}
	diff := graphBytes(t, dir)[a.ID+"/change.diff"]
	const notes = "Say \"zero\" once.\nAnd leave storage alone."
	for _, args := range [][]string{
		{"--notes", notes, dir, a.Name, "accepted"},
		{"--notes", notes, dir, "engine.archetype-storage", "superseded"},
	} {
		if code, _, errw := run(append([]string{"record"}, args...)...); code != ExitProblems {
			t.Errorf("%v: exit %d %s", args, code, errw)
		}
	}
	if code, _, errw := run("record", "--notes", notes, dir, a.Name, "rejected"); code != ExitOK {
		t.Fatalf("reject: exit %d %s", code, errw)
	}
	after := graphBytes(t, dir)
	if !reflect.DeepEqual(design(after), design(before)) {
		t.Error("rejecting changed the design")
	}
	r := recordOf(t, dir, a.Name)
	if r["status"] != "rejected" || r["notes"] != notes || after[a.ID+"/change.diff"] != diff || r["change"] == nil {
		t.Errorf("the rejected proposal: %v", r)
	}
	if code, _, _ := run("record", dir, a.Name, "accepted"); code != ExitProblems {
		t.Error("a rejected proposal is accepted")
	}
}

// A graph that moved on where the change is refuses it whole. Elsewhere it does
// not matter.
func TestAcceptAfterTheGraphMovedOn(t *testing.T) {
	dir, changed := changedEngine(t)
	base := testutil.Copy(t, dir)
	editNode(t, dir, "engine.renderer", func(m map[string]any) { m["intent"] = "Draws." })
	a, _ := propose(t, "--base", base, dir, changed)
	if !a.Applies {
		t.Fatalf("it does not apply: %s", a.Why)
	}
	vector := func(intent string) {
		editNode(t, dir, "engine.math.vector", func(m map[string]any) { m["intent"] = intent })
	}
	vector("Something else.")
	before := graphBytes(t, dir)
	if c := recordOf(t, dir, a.Name)["change"].(map[string]any); c["applies"] != false || !strings.Contains(c["why"].(string), "node.json") {
		t.Errorf("the change: %v", c)
	}
	code, _, errw := run("record", dir, a.Name, "accepted")
	if code != ExitProblems || !strings.Contains(errw, "nothing is changed") {
		t.Errorf("exit %d %s", code, errw)
	}
	if !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Error("a refused change was applied in part")
	}
	// one made from the same old base is kept, with a warning
	addNode(t, changed, "LIB-01a27fdb-b6e4-71ff-8000-000000000002", "library", "more", "engine", map[string]any{
		"class": "burn", "intent": "More.", "invariants": []any{"It adds nothing."}}, "")
	b, errw := propose(t, "--base", base, dir, changed)
	if b.Applies || b.ID == a.ID || !strings.Contains(errw, "warning") {
		t.Errorf("%+v %s", b, errw)
	}
}

// Two changes that each lint and do not together: the second is refused by the
// errors it would leave.
func TestAcceptThatWouldLeaveErrors(t *testing.T) {
	dir := gameEngineCopy(t)
	one, two := testutil.Copy(t, dir), testutil.Copy(t, dir)
	for i, c := range []string{one, two} {
		addNode(t, c, "LIB-01a27fdb-b6e4-71ff-8000-00000000000"+string(rune('1'+i)), "library", "extra", "engine", map[string]any{
			"class": "burn", "intent": "Something added.", "invariants": []any{"It adds nothing."}}, "")
	}
	a, _ := propose(t, "--name", "one", dir, one)
	propose(t, "--name", "two", "--base", gameEngineCopy(t), dir, two)
	if code, _, errw := run("record", dir, a.Name, "accepted"); code != ExitOK {
		t.Fatal(errw)
	}
	before := graphBytes(t, dir)
	code, _, errw := run("record", dir, "two", "accepted")
	if code != ExitProblems || !strings.Contains(errw, "would have errors") || !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Errorf("exit %d %s", code, errw)
	}
}

// A command that was cut off leaves the proposal open, even in a graph with
// errors, and accepting it again applies the rest.
func TestAcceptAfterItWasCutOff(t *testing.T) {
	dir, changed := changedEngine(t)
	want := design(graphBytes(t, changed))
	a, _ := propose(t, dir, changed)
	files, err := nodeByPath(t, dir, a.Name).Change()
	if err != nil {
		t.Fatal(err)
	}
	// the decision's manifest is there and its text is not, so the graph has errors
	src, err := os.ReadFile(filepath.Join(changed, "graph", pooledID, "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, dir, map[string]string{"graph/" + pooledID + "/node.json": string(src)})
	if code, _, _ := run("lint", dir); code != ExitProblems {
		t.Fatalf("the half applied graph has no error (%d files)", len(files))
	}
	if code, out, errw := run("record", dir, a.Name, "accepted"); code != ExitOK {
		t.Fatalf("exit %d %s%s", code, out, errw)
	}
	if !reflect.DeepEqual(design(graphBytes(t, dir)), want) {
		t.Error("the design is not the changed copy")
	}
}

// When a file cannot be written, those written before it are put back.
func TestApplyThatFailsPutsEverythingBack(t *testing.T) {
	dir, changed := changedEngine(t)
	a, _ := propose(t, dir, changed)
	files, err := nodeByPath(t, dir, a.Name).Change()
	if err != nil {
		t.Fatal(err)
	}
	before := graphBytes(t, dir)
	for fail := 1; fail <= len(files); fail++ {
		at := 0
		err := arch.ApplyChange(filepath.Join(dir, "graph"), files, func(file string, data []byte) error {
			if at++; at == fail {
				return os.ErrPermission
			}
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return err
			}
			return os.WriteFile(file, data, 0o644)
		})
		if err == nil || !reflect.DeepEqual(before, graphBytes(t, dir)) {
			t.Errorf("write %d failed: %v, and the graph is not as it was", fail, err)
		}
	}
}

// Removing a node takes its folder away, and what the proposal is about is a
// node that stays.
func TestAChangeThatRemovesANode(t *testing.T) {
	dir := gameEngineCopy(t)
	addLibrary(t, dir)
	changed := testutil.Copy(t, dir)
	if err := os.RemoveAll(filepath.Join(changed, "graph", newLibraryID)); err != nil {
		t.Fatal(err)
	}
	a, _ := propose(t, "--name", "less", dir, changed)
	if about := nodeByPath(t, dir, "less").Manifest.About; !reflect.DeepEqual(about, []string{idOf(t, dir, "engine")}) {
		t.Errorf("about %v", about)
	}
	if code, _, errw := run("record", dir, a.Name, "accepted"); code != ExitOK {
		t.Fatal(errw)
	}
	if _, err := os.Stat(filepath.Join(dir, "graph", newLibraryID)); !os.IsNotExist(err) {
		t.Errorf("the folder stays: %v", err)
	}
}

func TestProposeRefusals(t *testing.T) {
	dir, changed := changedEngine(t)
	dropped(t, "--name", "talk", dir, writeText(t, "talk.md", "x\n"))
	dropped(t, "--name", "aside", dir, writeText(t, "aside.md", "x\n"))
	if code, _, errw := run("record", dir, "aside", "set-aside"); code != ExitOK {
		t.Fatal(errw)
	}
	before := graphBytes(t, dir)
	copyWith := func(change func(c string)) string {
		c := testutil.Copy(t, dir)
		change(c)
		return c
	}
	for name, c := range map[string]struct {
		args []string
		code int
		says string
	}{
		"no change":             {[]string{dir, testutil.Copy(t, dir)}, ExitProblems, "the same"},
		"an edited drop":        {[]string{dir, copyWith(func(c string) { os.RemoveAll(filepath.Join(c, "graph", idOf(t, c, "talk"))) })}, ExitProblems, "a drop is never edited"},
		"another proposal":      {[]string{dir, copyWith(func(c string) { os.RemoveAll(filepath.Join(c, "graph", idOf(t, c, "engine.promote-the-ecs"))) })}, ExitProblems, "no other proposal"},
		"a moved status":        {[]string{dir, copyWith(func(c string) { run("record", c, "engine.promote-the-ecs", "rejected") })}, ExitProblems, "moves no status"},
		"a parked node":         {[]string{dir, copyWith(func(c string) { editNode(t, c, "engine", func(m map[string]any) { m["status"] = "parked" }) })}, ExitProblems, "moves no status"},
		"a graph with errors":   {[]string{dir, copyWith(func(c string) { editNode(t, c, "engine", func(m map[string]any) { m["kind"] = "castle" }) })}, ExitProblems, "changed graph"},
		"a name that is used":   {[]string{"--name", "talk", "--base", gameEngineCopy(t), dir, changed}, ExitProblems, "already used"},
		"from no drop":          {[]string{"--from", "engine", "--base", gameEngineCopy(t), dir, changed}, ExitProblems, "names a drop"},
		"from a drop set aside": {[]string{"--from", "aside", "--base", gameEngineCopy(t), dir, changed}, ExitProblems, "set-aside"},
		"an unknown cost":       {[]string{"--undo", "free", dir, changed}, ExitUsage, "cheap, costly, one-way"},
		"no graph":              {[]string{dir, t.TempDir()}, ExitUsage, "no graph"},
		"nothing":               {nil, ExitUsage, "Usage"},
	} {
		code, _, errw := run(append([]string{"propose"}, c.args...)...)
		if code != c.code || !strings.Contains(errw, c.says) {
			t.Errorf("%s: exit %d %q", name, code, errw)
		}
		if !reflect.DeepEqual(before, graphBytes(t, dir)) {
			t.Fatalf("%s: a refused proposal changed the graph", name)
		}
	}
}

// A change made by hand moves the records its new decision settles as one made
// from edits does: every cite of the replaced decision says so, nothing else in
// those files changes, and the impact counts the move.
func TestProposeMovesWhatADecisionSettles(t *testing.T) {
	dir := gameEngineCopy(t)
	addNode(t, dir, pooledID, "decision", "pooled", "engine", map[string]any{"status": "accepted", "about": []any{"@engine.ecs.storage"}}, "Pooled.")
	other, asked := "ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb31", "Q-01a27fdb-b6e4-71fe-8370-f0a67aaffb30"
	addNode(t, dir, asked, "question", "how-big", "engine",
		map[string]any{"status": "open", "undo": "cheap", "options": []any{"Big."}, "about": []any{"@engine"}}, "How big?")
	addNode(t, dir, other, "decision", "leans-on-it", "engine",
		map[string]any{"status": "accepted", "about": []any{"@engine"}, "cites": []any{map[string]any{"ref": asked}, map[string]any{"ref": pooledID}}}, "Leans.")
	before := graphBytes(t, dir)
	changed := testutil.Copy(t, dir)
	addNode(t, changed, "ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb32", "decision", "paged", "engine", map[string]any{"status": "accepted",
		"about": []any{"@engine.math"}, "supersedes": pooledID, "cites": []any{map[string]any{"ref": pooledID}, map[string]any{"ref": asked}}}, "Paged.")
	added := "Q-01a27fdb-b6e4-71fe-8370-f0a67aaffb33"
	addNode(t, changed, added, "question", "page-size", "engine",
		map[string]any{"status": "open", "undo": "cheap", "options": []any{"Small."}, "about": []any{"@engine"}}, "How small?")
	editNode(t, changed, "engine.paged", func(m map[string]any) { m["cites"] = append(m["cites"].([]any), map[string]any{"ref": added}) })
	changedBefore, base := graphBytes(t, changed), testutil.Copy(t, dir)

	code, out, errw := run("propose", "--name", "page", dir, changed)
	if code != ExitOK || !strings.Contains(out, "replaces the decision engine.pooled,") || !strings.Contains(out, "answers the open question engine.how-big,") {
		t.Fatalf("exit %d %s%s", code, out, errw)
	}
	if !reflect.DeepEqual(design(graphBytes(t, dir)), design(before)) || !reflect.DeepEqual(graphBytes(t, changed), changedBefore) {
		t.Error("proposing changed the design or the copy it was given")
	}
	a, _ := propose(t, "--name", "page", "--base", base, dir, changed)
	stale := false
	for _, u := range a.Report.Impact.Units {
		stale = stale || u.Name == "engine.ecs.storage"
	}
	if !stale {
		t.Errorf("the replaced decision's node is not stale: %v", a.Report.Impact.Units)
	}
	if code, _, errw := run("record", dir, "page", "accepted"); code != ExitOK {
		t.Fatal(errw)
	}
	after := graphBytes(t, dir)
	was, now := before[other+"/node.json"], after[other+"/node.json"]
	if m := nodeByPath(t, dir, "engine.leans-on-it").Manifest; m.Cites[0].Superseded || !m.Cites[1].Superseded || len(m.Cites) != 2 {
		t.Errorf("the cites: %+v", m.Cites)
	}
	bare := strings.NewReplacer(" ", "", "\n", "")
	if strings.Replace(bare.Replace(now), `,"superseded":true`, "", 1) != bare.Replace(was) {
		t.Errorf("more than the cite changed:\n%s\n%s", was, now)
	}
	if o, q := nodeByPath(t, dir, "engine.pooled").Manifest.Status, nodeByPath(t, dir, "engine.how-big").Manifest.Status; o != "superseded" || q != "answered" {
		t.Errorf("%s, %s", o, q)
	}
	if s := nodeByPath(t, dir, "engine.page-size").Manifest.Status; s != "open" {
		t.Errorf("a question the change adds is %s", s)
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Error(out)
	}
}

func TestProposeRefusesAReplacedDecisionThatAProposalCites(t *testing.T) {
	dir := gameEngineCopy(t)
	addNode(t, dir, pooledID, "decision", "pooled", "engine", map[string]any{"status": "accepted", "about": []any{"@engine"}}, "Pooled.")
	cite := func(superseded bool) {
		editNode(t, dir, "engine.promote-the-ecs", func(m map[string]any) {
			m["cites"] = []any{map[string]any{"ref": pooledID, "superseded": superseded}}
		})
	}
	for _, says := range []bool{false, true} {
		cite(says)
		changed := testutil.Copy(t, dir)
		addNode(t, changed, "ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb32", "decision", "paged", "engine",
			map[string]any{"status": "accepted", "about": []any{"@engine"}, "supersedes": pooledID}, "Paged.")
		before := graphBytes(t, dir)
		code, _, errw := run("propose", dir, changed)
		if says && code != ExitOK {
			t.Errorf("a cite that says so is refused: %s", errw)
		}
		if !says && (code != ExitProblems || !strings.Contains(errw, "write \"superseded\": true on that cite first") || !reflect.DeepEqual(before, graphBytes(t, dir))) {
			t.Errorf("exit %d %s", code, errw)
		}
	}
}

func TestLintOfAProposalsChange(t *testing.T) {
	dir, changed := changedEngine(t)
	a, _ := propose(t, dir, changed)
	folder := filepath.Join(dir, "graph", a.ID)
	diff, err := os.ReadFile(filepath.Join(folder, "change.diff"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{
		"nothing":     "",
		"no change":   "hello\n",
		"cut off":     string(diff[:len(diff)-10]),
		"out of it":   strings.ReplaceAll(string(diff), newLibraryID+"/", "../"),
		"into a drop": strings.ReplaceAll(string(diff), newLibraryID, "DROP-"+newLibraryID[len("LIB-"):]),
	} {
		put("change.diff", text)
		if code, out, _ := run("lint", dir); code != ExitProblems || !strings.Contains(out, "[bad-change]") {
			t.Errorf("%s: exit %d %s", name, code, out)
		}
	}
	put("change.diff", string(diff))
	put("report.json", "{")
	if code, out, _ := run("lint", dir); code != ExitProblems || !strings.Contains(out, "[bad-change]") {
		t.Errorf("a bad report: exit %d %s", code, out)
	}
	put("report.json", "{}")
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("lint: %s", out)
	}
	editNode(t, dir, "engine.archetype-storage", func(m map[string]any) {
		m["files"] = []any{map[string]any{"path": "text.md", "type": "change"}}
	})
	if code, out, _ := run("lint", dir); code != ExitProblems || !strings.Contains(out, "only a proposal") {
		t.Errorf("a decision with a change: exit %d %s", code, out)
	}
}

// An open and a rejected proposal make nothing stale.
func TestAProposalMakesNothingStale(t *testing.T) {
	dir, changed := changedEngine(t)
	built := func() string {
		if code, _, errw := run("evals", dir); code != ExitOK {
			t.Fatal(errw)
		}
		doc, _ := readEvals(t, dir)
		return doc.Graph
	}
	before := built()
	a, _ := propose(t, dir, changed)
	if got := built(); got != before {
		t.Error("an open proposal makes the results stale")
	}
	if code, _, errw := run("record", "--notes", "No.", dir, a.Name, "rejected"); code != ExitOK {
		t.Fatal(errw)
	}
	if got := built(); got != before {
		t.Error("a rejected proposal makes the results stale")
	}
}

// The change a proposal holds is one git can apply.
func TestGitAppliesAProposal(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir, changed := changedEngine(t)
	a, _ := propose(t, dir, changed)
	cmd := exec.Command(git, "apply", filepath.Join(a.ID, "change.diff"))
	cmd.Dir = filepath.Join(dir, "graph")
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !reflect.DeepEqual(design(graphBytes(t, dir)), design(graphBytes(t, changed))) {
		t.Error("git gives another design")
	}
}
