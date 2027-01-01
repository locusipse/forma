package cli

import (
	"encoding/json"
	"github.com/locusipse/forma/internal/arch"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

const talk = "A zero vector has no direction, so asking for one fails.\n\nStorage should be pooled.\nMaybe there is a second renderer.\nThe weather is nice.\n"

type edit = map[string]any

// drafted is the game engine with a drop, and edits made for it: an invariant
// and a decision the drop states and a question it leaves open.
func drafted(t *testing.T) (dir string, set map[string]any) {
	t.Helper()
	dir = gameEngineCopy(t)
	dropped(t, "--name", "talk", dir, writeText(t, "talk.md", talk))
	vector, storage, engine := idOf(t, dir, "engine.math.vector"), idOf(t, dir, "engine.ecs.storage"), idOf(t, dir, "engine")
	return dir, map[string]any{
		"graph": readIntake(t, dir)["graph"], "name": "zero", "text": "Zero has no direction.", "undo": "cheap",
		"edits": []any{
			edit{"op": "change", "node": vector, "manifest": edit{"invariants": []any{"A zero vector has no direction."}}},
			// a manifest may be text, and a label stands for the ID of a new node
			edit{"op": "add", "node": "@pooled", "manifest": `{"kind":"decision","name":"pooled","parent":"` + engine + `","about":["` + storage + `"]}`, "text": "Storage is pooled."},
			edit{"op": "add", "node": "@second", "manifest": edit{"kind": "question", "name": "second-renderer", "parent": engine, "about": []any{engine},
				"options": []any{"Yes.", "No."}, "undo": "costly", "cites": []any{edit{"ref": "@pooled"}}}, "text": "Is there a second renderer?"},
		},
		"statements": []any{
			edit{"node": vector, "part": "invariants[0]", "first": 1, "last": 1, "words": "A zero vector has   no direction"},
			edit{"node": "@pooled", "part": "node", "first": 3, "last": 3, "words": "Storage should be pooled."},
			edit{"node": "@second", "part": "text", "first": 4, "last": 4, "words": "a second renderer"},
		},
	}
}

func readIntake(t *testing.T, dir string) map[string]any {
	t.Helper()
	code, out, errw := run("intake", dir, "talk")
	var a map[string]any
	if err := json.Unmarshal([]byte(out), &a); code != ExitOK || err != nil {
		t.Fatalf("intake: exit %d %v %s", code, err, errw)
	}
	return a
}

func editsFile(t *testing.T, set map[string]any) string {
	t.Helper()
	b, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	return writeText(t, "edits.json", string(b))
}

func manifestAt(t *testing.T, dir, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(nodeByPath(t, dir, path).File())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestIntakeGivesTheDropAndTheGraph(t *testing.T) {
	dir, _ := drafted(t)
	before := graphBytes(t, dir)
	a := readIntake(t, dir)
	drop := a["drop"].(map[string]any)
	lines := drop["lines"].([]any)
	if len(lines) != 5 || drop["status"] != "new" || !reflect.DeepEqual(lines[2], map[string]any{"line": 3.0, "text": "Storage should be pooled."}) {
		t.Errorf("drop: %v", drop)
	}
	for _, n := range a["nodes"].([]any) {
		n := n.(map[string]any)
		var m map[string]any
		if err := json.Unmarshal([]byte(n["manifest"].(string)), &m); err != nil {
			t.Fatal(err)
		}
		if m["kind"] == "drop" || m["kind"] == "proposal" || m["id"] != nil || m["files"] != nil {
			t.Errorf("node: %v", n)
		}
	}
	if !reflect.DeepEqual(graphBytes(t, dir), before) {
		t.Error("intake changed the graph")
	}
	if code, _, errw := run("intake", dir, "engine.math"); code != ExitProblems || !strings.Contains(errw, "not a drop") {
		t.Errorf("a node that is no drop: exit %d %s", code, errw)
	}
}

func TestProposeEditsMarksEveryPart(t *testing.T) {
	dir, set := drafted(t)
	before := graphBytes(t, dir)
	file := editsFile(t, set)
	code, out, errw := run("propose", "--edits", file, "--from", "talk", "--json", dir)
	if code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	var a proposed
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatal(err)
	}
	marks := map[string]string{}
	for _, it := range a.Report.Items {
		marks[it.Name+" "+it.Part] = it.Mark
		if (it.Mark == "stated") != (it.First > 0 && it.Words != "") {
			t.Errorf("a stated part names its passage and no other does: %+v", it)
		}
	}
	want := map[string]string{
		"engine.math.vector invariants[0]":  "stated",
		"engine.pooled node":                "stated",
		"engine.pooled text":                "inferred",
		"engine.second-renderer node":       "inferred",
		"engine.second-renderer text":       "stated",
		"engine.second-renderer options[0]": "inferred",
		"engine.second-renderer options[1]": "inferred",
		"engine.second-renderer undo":       "inferred",
		"engine.second-renderer cites[0]":   "inferred",
	}
	for k, v := range want {
		if marks[k] != v {
			t.Errorf("%s is %q, not %s", k, marks[k], v)
		}
	}
	after := graphBytes(t, dir)
	if !reflect.DeepEqual(design(after), design(before)) || !a.Applies {
		t.Error("proposing changed the design, or it does not apply")
	}
	if got := manifestAt(t, dir, "talk"); got["status"] != "processed" || !reflect.DeepEqual(got["unplaced"], []any{map[string]any{"first": 5.0, "last": 5.0}}) {
		t.Errorf("the drop: %v", got)
	}
	// the same edits answer with the same proposal, though they mint other IDs
	if _, again, _ := run("propose", "--edits", file, "--from", "talk", "--json", dir); again != out {
		t.Errorf("again:\n%s\nfirst:\n%s", again, out)
	}
	if !reflect.DeepEqual(graphBytes(t, dir), after) {
		t.Error("proposing again changed the graph")
	}
	set["name"] = "other"
	if code, _, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", dir); code != ExitProblems || !strings.Contains(errw, "open proposal already") {
		t.Errorf("other edits: exit %d %s", code, errw)
	}
	if code, _, errw := run("record", dir, "zero", "accepted"); code != ExitOK {
		t.Fatalf("accept: %s", errw)
	}
	q := manifestAt(t, dir, "engine.second-renderer")
	pooled := idOf(t, dir, "engine.pooled")
	if q["status"] != "open" || q["cites"].([]any)[0].(map[string]any)["ref"] != pooled {
		t.Errorf("the question: %v", q)
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Error(out)
	}
}

// A run that was cut off between the proposal and the drop is mended by the
// same command.
func TestProposeEditsAfterItWasCutOff(t *testing.T) {
	dir, set := drafted(t)
	file := editsFile(t, set)
	drop := nodeByPath(t, dir, "talk").File()
	was, _ := os.ReadFile(drop)
	run("propose", "--edits", file, "--from", "talk", dir)
	want, _ := os.ReadFile(drop)
	if err := os.WriteFile(drop, was, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errw := run("propose", "--edits", file, "--from", "talk", dir); code != ExitOK {
		t.Fatal(errw)
	}
	if got, _ := os.ReadFile(drop); string(got) != string(want) {
		t.Errorf("the drop:\n%s\nnot\n%s", got, want)
	}
}

func TestSendingBackMakesTheDropNew(t *testing.T) {
	dir, set := drafted(t)
	before := graphBytes(t, dir)
	run("propose", "--edits", editsFile(t, set), "--from", "talk", dir)
	if code, _, errw := run("record", "--notes", "Not pooled.", dir, "zero", "rejected"); code != ExitOK {
		t.Fatal(errw)
	}
	after := graphBytes(t, dir)
	for p, b := range before {
		if after[p] != b {
			t.Errorf("%s is not as it was:\n%s", p, after[p])
		}
	}
	want := []any{map[string]any{"name": "zero", "text": "Zero has no direction.", "notes": "Not pooled."}}
	if got := readIntake(t, dir)["sent_back"]; !reflect.DeepEqual(got, want) {
		t.Errorf("sent back: %v", got)
	}
	// a second try may use the name again
	if code, _, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", dir); code != ExitOK {
		t.Fatal(errw)
	}
	nodeByPath(t, dir, "zero-2")
}

func TestProposeEditsRefusals(t *testing.T) {
	first := func(set map[string]any, list string) map[string]any { return set[list].([]any)[0].(map[string]any) }
	for name, c := range map[string]struct {
		change func(set map[string]any)
		kind   string
		says   string
	}{
		"words not in the lines":   {func(s map[string]any) { first(s, "statements")["words"] = "has a direction" }, "edits", "are not in lines 1 to 1"},
		"words in other lines":     {func(s map[string]any) { first(s, "statements")["first"], first(s, "statements")["last"] = 3, 4 }, "edits", "are not in lines 3 to 4"},
		"lines past the end":       {func(s map[string]any) { first(s, "statements")["last"] = 6 }, "edits", "lines 1 to 5"},
		"a part not changed":       {func(s map[string]any) { first(s, "statements")["part"] = "intent" }, "edits", `do not change "intent"`},
		"stated twice":             {func(s map[string]any) { s["statements"] = append(s["statements"].([]any), first(s, "statements")) }, "edits", "stated twice"},
		"a decision nobody stated": {func(s map[string]any) { s["statements"] = s["statements"].([]any)[:1] }, "edits", "@pooled is a decision that no passage"},
		"lint errors": {func(s map[string]any) {
			s["edits"].([]any)[2].(map[string]any)["manifest"].(map[string]any)["about"] = []any{"@nothing"}
		}, "edits", "@second/node.json"},
		"a status": {func(s map[string]any) { first(s, "edits")["manifest"] = edit{"status": "parked"} }, "edits", `writes "status" itself`},
		"a drop": {func(s map[string]any) {
			first(s, "edits")["op"], first(s, "edits")["node"] = "add", "@d"
			first(s, "edits")["manifest"] = edit{"kind": "drop"}
		}, "edits", "cannot be added"},
		"two edits of a node":  {func(s map[string]any) { s["edits"] = append(s["edits"].([]any), first(s, "edits")) }, "edits", "has an edit already"},
		"no edit":              {func(s map[string]any) { s["edits"] = []any{} }, "edits", "no edit"},
		"no cost to undo":      {func(s map[string]any) { delete(s, "undo") }, "edits", "undo is one of"},
		"an unknown key":       {func(s map[string]any) { s["note"] = "x" }, "edits", "unknown field"},
		"a graph that changed": {func(s map[string]any) { s["graph"] = "0" }, "graph-changed", "not the one the edits were made for"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, set := drafted(t)
			before := graphBytes(t, dir)
			c.change(set)
			code, out, _ := run("propose", "--edits", editsFile(t, set), "--from", "talk", "--json", dir)
			var a refusal
			if err := json.Unmarshal([]byte(out), &a); err != nil || code != ExitProblems {
				t.Fatalf("exit %d %v %s", code, err, out)
			}
			if a.Refused != c.kind || !strings.Contains(a.Why, c.says) {
				t.Errorf("%+v", a)
			}
			if strings.Contains(a.Why, os.TempDir()) {
				t.Errorf("it names the copy's folder: %s", a.Why)
			}
			if !reflect.DeepEqual(graphBytes(t, dir), before) {
				t.Error("the graph changed")
			}
		})
	}
	dir, set := drafted(t)
	for _, args := range [][]string{{dir}, {"--from", "talk", "--undo", "cheap", dir}, {"--from", "talk", dir, dir}} {
		if code, _, _ := run(append([]string{"propose", "--edits", editsFile(t, set)}, args...)...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

// Edits change only the keys they give, take a key away with null and remove a
// node with its folder.
func TestEditsOfNodesThatAreThere(t *testing.T) {
	dir, set := drafted(t)
	vector := nodeByPath(t, dir, "engine.math.vector")
	was, _ := os.ReadFile(vector.File())
	set["edits"] = []any{edit{"op": "change", "node": vector.ID, "manifest": edit{"intent": "Adds & scales."}, "text": "Prose."}}
	set["statements"] = []any{}
	if code, _, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", dir); code != ExitOK {
		t.Fatal(errw)
	}
	run("record", dir, "zero", "accepted")
	m := manifestAt(t, dir, "engine.math.vector")
	var old map[string]any
	_ = json.Unmarshal(was, &old)
	for k, v := range old {
		if k != "intent" && k != "files" && !reflect.DeepEqual(m[k], v) {
			t.Errorf("%s is %v, not %v", k, m[k], v)
		}
	}
	if m["intent"] != "Adds & scales." {
		t.Errorf("intent %v", m["intent"])
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(vector.File()), "text.md")); string(b) != "Prose.\n" {
		t.Errorf("text %q", b)
	}
	dropped(t, "--name", "talk-2", dir, writeText(t, "b.md", "Vectors need no purpose.\n"))
	set["graph"], set["edits"] = readIntake(t, dir)["graph"], []any{edit{"op": "change", "node": vector.ID, "manifest": edit{"intent": nil}}}
	if code, _, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk-2", dir); code != ExitOK {
		t.Fatal(errw)
	}
	run("record", dir, "zero-2", "accepted")
	if _, has := manifestAt(t, dir, "engine.math.vector")["intent"]; has {
		t.Error("null did not take the key away")
	}
}

func TestLintOfUnplacedLines(t *testing.T) {
	for spans, ok := range map[string]bool{`[{"first":1,"last":2},{"first":4,"last":5}]`: true, `[{"first":0,"last":1}]`: false,
		`[{"first":2,"last":1}]`: false, `[{"first":4,"last":6}]`: false, `[{"first":2,"last":3},{"first":3,"last":4}]`: false} {
		dir, _ := drafted(t)
		var v any
		_ = json.Unmarshal([]byte(spans), &v)
		editNode(t, dir, "talk", func(m map[string]any) { m["unplaced"] = v })
		if code, out, _ := run("lint", dir); (code == ExitOK) != ok {
			t.Errorf("%s: exit %d %s", spans, code, out)
		}
	}
	dir := testutil.Copy(t, gameEngineCopy(t))
	editNode(t, dir, "engine.math", func(m map[string]any) { m["unplaced"] = []any{map[string]any{"first": 1, "last": 1}} })
	if code, _, _ := run("lint", dir); code == ExitOK {
		t.Error("a node that is no drop has unplaced lines")
	}
}

// A new decision that replaces one, or that settles a question, moves it when it is
// accepted and not before. A field that is not used may be the empty string.
func TestProposeEditsSaysWhatItReplacesAndAnswers(t *testing.T) {
	dir, set := drafted(t)
	engine := idOf(t, dir, "engine")
	addNode(t, dir, pooledID, "decision", "one-renderer", "engine", map[string]any{"status": "accepted", "about": []any{"@engine"}}, "One renderer.")
	addNode(t, dir, "Q-01a27fdb-b6e4-71fe-8370-f0a67aaffb30", "question", "how-many", "engine",
		map[string]any{"status": "open", "undo": "cheap", "options": []any{"One.", "Two."}, "about": []any{"@engine"}}, "How many?")
	question := idOf(t, dir, "engine.how-many")
	set["graph"] = readIntake(t, dir)["graph"]
	set["edits"] = []any{edit{"op": "add", "node": "@two", "text": "", "manifest": edit{"kind": "decision", "name": "two-renderers", "parent": engine, "about": []any{engine},
		"supersedes": pooledID, "cites": []any{edit{"ref": question}}}}}
	set["statements"] = []any{edit{"node": "@two", "part": "node", "first": 4, "last": 4, "words": "a second renderer"}}
	code, out, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", "--json", dir)
	var a proposed
	if err := json.Unmarshal([]byte(out), &a); err != nil || code != ExitOK {
		t.Fatalf("exit %d %v %s", code, err, errw)
	}
	if !reflect.DeepEqual(a.Report.Replaces, []string{"engine.one-renderer"}) || !reflect.DeepEqual(a.Report.Answers, []string{"engine.how-many"}) {
		t.Errorf("replaces %v, answers %v", a.Report.Replaces, a.Report.Answers)
	}
	status := func(name string) string { return nodeByPath(t, dir, name).Manifest.Status }
	if one, many := status("engine.one-renderer"), status("engine.how-many"); one != "accepted" || many != "open" {
		t.Errorf("before it is accepted: %s, %s", one, many)
	}
	accepted := testutil.Copy(t, dir)
	if code, _, errw := run("record", accepted, "zero", "accepted"); code != ExitOK {
		t.Fatal(errw)
	}
	old, asked := nodeByPath(t, accepted, "engine.one-renderer").Manifest, nodeByPath(t, accepted, "engine.how-many").Manifest
	if old.Status != "superseded" || old.SupersededBy != idOf(t, accepted, "engine.two-renderers") || asked.Status != "answered" || asked.Answer != "" {
		t.Errorf("accepted: %v %v", old, asked)
	}
	run("record", dir, "zero", "rejected")
	if one, many := status("engine.one-renderer"), status("engine.how-many"); one != "accepted" || many != "open" {
		t.Errorf("rejected: %s, %s", one, many)
	}
	set["edits"] = []any{edit{"op": "remove", "node": question, "manifest": "", "text": ""}}
	set["statements"] = []any{}
	if code, _, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", dir); code != ExitOK {
		t.Errorf("a removal with empty fields: %s", errw)
	}
}

// A change set says which of its parts are checks, and which nodes it adds with
// none: no accept, invariant, budget or promise.
func TestProposeEditsNamesTheChecksAndTheNodesWithNone(t *testing.T) {
	dir, set := drafted(t)
	engine := idOf(t, dir, "engine")
	set["edits"] = append(set["edits"].([]any),
		edit{"op": "add", "node": "@bare", "manifest": edit{"kind": "library", "name": "bare", "parent": engine, "intent": "Bare."}},
		edit{"op": "add", "node": "@kept", "manifest": edit{"kind": "library", "name": "kept", "parent": engine, "intent": "Kept.",
			"invariants": []any{"Nothing is lost."},
			"exposes":    []any{edit{"names": []any{"count"}, "promise": "The count is right."}, edit{"names": []any{"open"}}}}})
	code, out, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", "--json", dir)
	if code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	var a proposed
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatal(err)
	}
	var checks []string
	for _, it := range a.Report.Items {
		if it.Check {
			checks = append(checks, it.Name+" "+it.Part)
		}
	}
	slices.Sort(checks)
	want := []string{"engine.kept exposes[0]", "engine.kept invariants[0]", "engine.math.vector invariants[0]"}
	if !slices.Equal(checks, want) {
		t.Errorf("checks: %q", checks)
	}
	// A decision and a question need none.
	if !slices.Equal(a.Report.Unchecked, []string{"engine.bare"}) {
		t.Errorf("unchecked: %q", a.Report.Unchecked)
	}
}

// A check is stated only by a statement on that entry: one on the whole key
// would call stated whatever the model put under it.
func TestAStatementOnAWholeKeyStatesNoCheck(t *testing.T) {
	dir, set := drafted(t)
	engine := idOf(t, dir, "engine")
	set["edits"] = append(set["edits"].([]any),
		edit{"op": "add", "node": "@kept", "manifest": edit{"kind": "library", "name": "kept", "parent": engine, "intent": "Kept.",
			"invariants": []any{"Every sale is kept.", "Refunds need two people.", "An answer takes 5 ms."},
			"exposes":    []any{edit{"names": []any{"count"}, "promise": "The count is right."}}}},
		edit{"op": "add", "node": "@one", "manifest": edit{"kind": "library", "name": "one", "parent": engine, "intent": "One.",
			"invariants": []any{"Nothing is lost.", "Nothing is doubled."}}})
	set["statements"] = append(set["statements"].([]any),
		edit{"node": "@kept", "part": "invariants", "first": 1, "last": 1, "words": "zero"},
		edit{"node": "@kept", "part": "exposes", "first": 1, "last": 1, "words": "zero"},
		edit{"node": "@one", "part": "invariants[1]", "first": 1, "last": 1, "words": "zero"})
	marks := proposedMarks(t, dir, set)
	want := map[string]string{
		"engine.kept invariants[0]": "inferred", "engine.kept invariants[1]": "inferred", "engine.kept invariants[2]": "inferred",
		"engine.kept exposes[0]":   "inferred",
		"engine.one invariants[0]": "inferred", "engine.one invariants[1]": "stated",
	}
	for part, mark := range want {
		if marks[part] != mark {
			t.Errorf("%s is %q, not %s", part, marks[part], mark)
		}
	}
}

func proposedMarks(t *testing.T, dir string, set map[string]any) map[string]string {
	t.Helper()
	code, out, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", "--json", dir)
	if code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	var a proposed
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatal(err)
	}
	marks := map[string]string{}
	for _, it := range a.Report.Items {
		marks[it.Name+" "+it.Part] = it.Mark
	}
	return marks
}

// A check that is taken away is a check of the change, and a node that loses
// its last one has none.
func TestProposeEditsShowsARemovedCheck(t *testing.T) {
	dir := t.TempDir()
	graph := testutil.WriteGraph(t, filepath.Join(dir, "graph"), testutil.System("app"), testutil.Lib("gone", "app"), testutil.Lib("less", "app"))
	dropped(t, "--name", "talk", dir, writeText(t, "talk.md", "drop the rule\n"))
	set := map[string]any{"graph": readIntake(t, dir)["graph"], "name": "fewer", "text": "Fewer rules.", "undo": "cheap",
		"edits": []any{
			edit{"op": "change", "node": graph.ID("gone"), "manifest": edit{"invariants": nil, "exposes": []any{edit{"names": []any{"api"}}}}},
			edit{"op": "change", "node": graph.ID("less"), "manifest": edit{"invariants": nil}},
		},
		"statements": []any{edit{"node": graph.ID("less"), "part": "invariants", "first": 1, "last": 1, "words": "drop the rule"}}}
	code, out, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", "--json", dir)
	if code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	var a proposed
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatal(err)
	}
	var removed []string
	for _, it := range a.Report.Items {
		if it.Check && it.Does == "remove" {
			removed = append(removed, it.Mark+" "+it.Name+" "+it.Part)
		}
	}
	slices.Sort(removed)
	// The one entry that a key loses can be stated by the key.
	want := []string{"inferred app.gone exposes", "inferred app.gone invariants", "stated app.less invariants"}
	if !slices.Equal(removed, want) {
		t.Errorf("removed: %q", removed)
	}
	if !slices.Equal(a.Report.Unchecked, []string{"app.gone"}) {
		t.Errorf("unchecked: %q", a.Report.Unchecked)
	}
	// The command a gate names shows every check whole.
	shown := string(mustRun(t, "query", dir, "record", a.ID))
	var record struct {
		Records []struct {
			Change struct {
				Report changeReport `json:"report"`
			} `json:"change"`
		} `json:"records"`
	}
	if err := json.Unmarshal([]byte(shown), &record); err != nil || len(record.Records) != 1 {
		t.Fatal(err, shown)
	}
	if !slices.ContainsFunc(record.Records[0].Change.Report.Items, func(it arch.Item) bool {
		return it.Check && it.Does == "remove" && it.Name == "app.less" && it.Value == "x"
	}) {
		t.Error(shown)
	}
}

// A key states a removal only where the removal is all that happens to it: in a
// replacement the words are about what comes, not about what goes.
func TestAStatementOnAKeyStatesNoRemovalOfAReplacement(t *testing.T) {
	dir := t.TempDir()
	graph := testutil.WriteGraph(t, filepath.Join(dir, "graph"), testutil.System("app"), testutil.Lib("rule", "app"), testutil.Lib("term", "app"))
	dropped(t, "--name", "talk", dir, writeText(t, "talk.md", "Refunds need two people.\n"))
	words := "Refunds need two people."
	set := map[string]any{"graph": readIntake(t, dir)["graph"], "name": "refunds", "text": "Refunds.", "undo": "cheap",
		"edits": []any{
			edit{"op": "change", "node": graph.ID("rule"), "manifest": edit{"invariants": []any{words}}},
			edit{"op": "change", "node": graph.ID("term"), "manifest": edit{"exposes": []any{edit{"names": []any{"api"}}}}},
		},
		"statements": []any{
			edit{"node": graph.ID("rule"), "part": "invariants", "first": 1, "last": 1, "words": words},
			edit{"node": graph.ID("term"), "part": "exposes", "first": 1, "last": 1, "words": words},
		}}
	marks := proposedMarks(t, dir, set)
	for _, part := range []string{"app.rule invariants", "app.term exposes"} {
		if marks[part] != "inferred" {
			t.Errorf("the removal of %s is %q", part, marks[part])
		}
	}
}
