package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/testutil"
)

// askHome keeps a test from the person's own home.
func askHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FORMA_HOME", t.TempDir())
}

type askedAnswer struct {
	ID, Name, Folder, Status string
	Existed                  bool
	Refused, Why             string
}

// questionFile writes the input of forma ask: the usual question with the keys
// of change in place of its own; a nil value takes a key away.
func questionFile(t *testing.T, change map[string]any) string {
	t.Helper()
	q := map[string]any{
		"name": "zero-length", "text": "What is the direction of a zero vector?\n",
		"about": []any{"engine.math.vector"}, "options": []any{"none", "up"},
		"recommend": "none", "undo": "cheap",
	}
	for k, v := range change {
		if v == nil {
			delete(q, k)
		} else {
			q[k] = v
		}
	}
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	return writeText(t, "q.json", string(b))
}

func askJSON(t *testing.T, want int, args ...string) askedAnswer {
	t.Helper()
	code, out, errw := run(append([]string{"ask", "--json"}, args...)...)
	if code != want {
		t.Fatalf("ask %v: exit %d, not %d: %s%s", args, code, want, out, errw)
	}
	var a askedAnswer
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v\n%s%s", err, out, errw)
	}
	return a
}

// A question is one new node folder under the product, and nothing else changes.
func TestAskAddsAQuestion(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	before := graphBytes(t, dir)
	_, lintBefore, _ := run("lint", dir)
	a := askJSON(t, ExitOK, dir, questionFile(t, nil))
	n := nodeByPath(t, dir, "zero-length")
	m := n.Manifest
	if a.ID != n.ID || !strings.HasPrefix(a.ID, "Q-") || a.Name != "zero-length" || a.Status != "open" || a.Existed ||
		a.Folder != filepath.Join(dir, "graph", n.ID) {
		t.Errorf("the answer: %+v", a)
	}
	if n.Parent.Kind != arch.ProductKind || m.Status != "open" || m.Undo != "cheap" || m.Recommend != "none" ||
		!reflect.DeepEqual(m.Options, []string{"none", "up"}) || !reflect.DeepEqual(m.About, []string{idOf(t, dir, "engine.math.vector")}) {
		t.Errorf("the question: %+v", m)
	}
	after := graphBytes(t, dir)
	if got := after[n.ID+"/text.md"]; got != "What is the direction of a zero vector?\n" {
		t.Errorf("the text: %q", got)
	}
	for file, b := range before {
		if after[file] != b {
			t.Errorf("%s changed", file)
		}
	}
	if len(after) != len(before)+2 {
		t.Errorf("%d files were added, not 2", len(after)-len(before))
	}
	if code, lintAfter, _ := run("lint", dir); code != ExitOK || lintAfter != lintBefore {
		t.Errorf("lint: exit %d\n%s\nwas\n%s", code, lintAfter, lintBefore)
	}
	if code, _, errw := run("fmt", dir); code != ExitOK || !reflect.DeepEqual(after, graphBytes(t, dir)) {
		t.Errorf("fmt: exit %d %s", code, errw)
	}
}

// Only about, options and undo are needed, and a name is made from the ID. The
// input can be the standard input and an about can end an ID.
func TestAskWithOnlyWhatIsNeeded(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	vector := idOf(t, dir, "engine.math.vector")
	old := stdin
	t.Cleanup(func() { stdin = old })
	input := `{"about": ["` + vector[len(vector)-8:] + `", "engine.math.vector"], "options": ["yes"], "undo": "one-way"}`
	stdin = strings.NewReader(input)
	a := askJSON(t, ExitOK, dir, "-")
	n := nodeByPath(t, dir, a.Name)
	if !strings.HasPrefix(a.Name, "question-") || n.Manifest.Recommend != "" || len(n.Manifest.Files) != 0 ||
		!reflect.DeepEqual(n.Manifest.About, []string{vector}) {
		t.Errorf("%+v %+v", a, n.Manifest)
	}
	stdin = strings.NewReader(input)
	if again := askJSON(t, ExitOK, dir, "-"); again.ID != a.ID || !again.Existed {
		t.Errorf("asked again with no name: %+v", again)
	}
}

func TestAskInWords(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	t.Chdir(dir)
	file := questionFile(t, nil)
	out := mustRun(t, "ask", file)
	id := idOf(t, ".", "zero-length")
	if want := "zero-length: open (" + filepath.Join("graph", id) + ")\n"; out != want {
		t.Errorf("%q, not %q", out, want)
	}
	if out := mustRun(t, "ask", file); out != "zero-length: open, asked before ("+filepath.Join("graph", id)+")\n" {
		t.Errorf("%q", out)
	}
}

// The same content gives the question that is there, also once it is answered,
// and a used name with other content is refused.
func TestAskAgain(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	file := questionFile(t, nil)
	first := askJSON(t, ExitOK, dir, file)
	before := graphBytes(t, dir)
	again := askJSON(t, ExitOK, dir, file)
	if again.ID != first.ID || !again.Existed || again.Status != "open" || again.Folder != first.Folder ||
		!reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Errorf("asked again: %+v", again)
	}
	mustRun(t, "record", "--answer", "up", dir, "zero-length", "answered")
	before = graphBytes(t, dir)
	again = askJSON(t, ExitOK, dir, file)
	if again.ID != first.ID || !again.Existed || again.Status != "answered" || !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Errorf("asked after the answer: %+v", again)
	}
	for name, change := range map[string]map[string]any{
		"text":      {"text": "Other?"},
		"no text":   {"text": nil},
		"about":     {"about": []any{"engine.math"}},
		"options":   {"options": []any{"up", "none"}},
		"recommend": {"recommend": "up"},
		"undo":      {"undo": "costly"},
	} {
		a := askJSON(t, ExitProblems, dir, questionFile(t, change))
		if a.Refused != "name" || !strings.Contains(a.Why, "already used") {
			t.Errorf("other %s: %+v", name, a)
		}
	}
	if !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Error("a refused question changed the graph")
	}
}

func TestAskRefusals(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	dropped(t, "--name", "talk", dir, writeText(t, "talk.md", "x\n"))
	before := graphBytes(t, dir)
	for name, c := range map[string]struct {
		input, kind, says string
		change            map[string]any
	}{
		"no about":            {kind: "input", says: "about", change: map[string]any{"about": nil}},
		"an empty about":      {kind: "input", says: "about", change: map[string]any{"about": []any{}}},
		"no options":          {kind: "input", says: "options", change: map[string]any{"options": nil}},
		"empty options":       {kind: "input", says: "options", change: map[string]any{"options": []any{}}},
		"no undo":             {kind: "input", says: "undo", change: map[string]any{"undo": nil}},
		"another undo":        {kind: "input", says: "one-way", change: map[string]any{"undo": "free"}},
		"an unknown key":      {kind: "input", says: `"Name"`, change: map[string]any{"Name": "x"}},
		"a repeated option":   {kind: "input", says: "twice", change: map[string]any{"options": []any{"up", "up"}}},
		"an empty option":     {kind: "input", says: "empty", change: map[string]any{"options": []any{"up", " "}}},
		"an empty name":       {kind: "input", says: "empty", change: map[string]any{"name": ""}},
		"an empty text":       {kind: "input", says: "empty", change: map[string]any{"text": " \n"}},
		"an empty recommend":  {kind: "input", says: "empty", change: map[string]any{"recommend": ""}},
		"an empty node":       {kind: "input", says: "empty", change: map[string]any{"about": []any{""}}},
		"a number for text":   {kind: "input", says: "text", change: map[string]any{"text": 1}},
		"a text for a list":   {kind: "input", says: "options", change: map[string]any{"options": "up"}},
		"not JSON":            {kind: "input", says: "JSON", input: "{"},
		"not an object":       {kind: "input", says: "object", input: "[]"},
		"two values":          {kind: "input", says: "JSON", input: "{} {}"},
		"a key twice":         {kind: "input", says: "JSON", input: `{"undo":"cheap","undo":"cheap"}`},
		"not UTF-8":           {kind: "input", says: "UTF-8", input: "{\"name\":\"\xff\"}"},
		"a node that is not":  {kind: "about", says: "no node", change: map[string]any{"about": []any{"engine.nope"}}},
		"a drop":              {kind: "about", says: "drop", change: map[string]any{"about": []any{"talk"}}},
		"a record":            {kind: "about", says: "question", change: map[string]any{"about": []any{"engine.table-allocator"}}},
		"a name with a dot":   {kind: "name", says: "cannot be a name", change: map[string]any{"name": "a.b"}},
		"a name a node has":   {kind: "name", says: "already used", change: map[string]any{"name": "engine"}},
		"the name a drop has": {kind: "name", says: "already used", change: map[string]any{"name": "talk"}},
	} {
		file := ""
		if c.change != nil {
			file = questionFile(t, c.change)
		} else {
			file = writeText(t, "q.json", c.input)
		}
		a := askJSON(t, ExitProblems, dir, file)
		if a.Refused != c.kind || !strings.Contains(a.Why, c.says) || a.ID != "" {
			t.Errorf("%s: %+v", name, a)
		}
		if code, out, errw := run("ask", dir, file); code != ExitProblems || out != "" || !strings.HasPrefix(errw, "forma: ") {
			t.Errorf("%s in words: exit %d %q %q", name, code, out, errw)
		}
	}
	if !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Error("a refused question changed the graph")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "graph", ".new-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestAskRefusesAGraphWithErrors(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	addNode(t, dir, "FEAT-01a27fdb-b6e4-71fe-8370-f0a67aaffb30", "feature", "no-audience", "engine", nil, "")
	before := graphBytes(t, dir)
	a := askJSON(t, ExitProblems, dir, questionFile(t, nil))
	if a.Refused != "graph" || !strings.Contains(a.Why, "audience") || !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Errorf("%+v", a)
	}
}

func TestAskUsage(t *testing.T) {
	askHome(t)
	ok := questionFile(t, nil)
	for name, c := range map[string]struct {
		args []string
		says string
	}{
		"nothing":      {nil, "Usage"},
		"too much":     {[]string{"a", "b", "c"}, "Usage"},
		"no such file": {[]string{gameEngineCopy(t), "none.json"}, "none.json"},
		"no graph":     {[]string{t.TempDir(), ok}, "no graph"},
		"another flag": {[]string{"--name", "x", ok}, "Usage"},
	} {
		if code, _, errw := run(append([]string{"ask"}, c.args...)...); code != ExitUsage || !strings.Contains(errw, c.says) {
			t.Errorf("%s: exit %d %q", name, code, errw)
		}
	}
	code, _, errw := run("ask", "-h")
	for _, says := range []string{"<file | ->", "about", "options", "undo", "recommend"} {
		if code != ExitOK || !strings.Contains(errw, says) {
			t.Errorf("-h: exit %d %q lacks %q", code, errw, says)
		}
	}
}

// The question is in the queue and is a record to decide on, holds back forma
// green for what it is about, is answered by forma record and makes no unit
// stale.
func TestAskIsAQuestionLikeAnyOther(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	base := testutil.Copy(t, dir)
	open := func() []string {
		var r greenReport
		_, out, errw := run("green", "--json", dir, "engine.math.vector")
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%v %s%s", err, out, errw)
		}
		var names []string
		for _, q := range r.Missing.Records {
			names = append(names, q.Name)
		}
		return names
	}
	if slices.Contains(open(), "zero-length") {
		t.Fatal("open before it was asked")
	}
	a := askJSON(t, ExitOK, dir, questionFile(t, nil))
	if !slices.Contains(open(), "zero-length") {
		t.Errorf("green: %v", open())
	}
	var queued bool
	for _, row := range queryJSON(t, dir, "queue")["queue"].([]any) {
		queued = queued || row.(map[string]any)["id"] == a.ID
	}
	if r := recordOf(t, dir, "zero-length"); !queued || r["id"] != a.ID || r["recommend"] != "none" || r["undo"] != "cheap" {
		t.Errorf("queued %v, the record %v", queued, r)
	}
	code, out, errw := run("impact", dir, base)
	if code != ExitOK || !strings.Contains(out, "units gone stale (0)") || !strings.Contains(out, "evals to redo (0)") {
		t.Errorf("impact: exit %d %s%s", code, out, errw)
	}
	mustRun(t, "record", "--answer", "none", dir, "zero-length", "answered")
	if slices.Contains(open(), "zero-length") {
		t.Errorf("green after the answer: %v", open())
	}
}

// In a project folder, as forma drop and forma propose: no commit.
func TestAskInAProjectMakesNoCommit(t *testing.T) {
	h, _ := projectSetup(t)
	codeRepo(t, "engine")
	mustRun(t, "project", "new", "--name", "shop")
	folder := listed(t, h)[0].Dir
	was := gitIn(t, folder, "rev-parse", "HEAD")
	a := askJSON(t, ExitOK, folder, questionFile(t, map[string]any{"about": []any{"shop"}}))
	if now := gitIn(t, folder, "rev-parse", "HEAD"); now != was {
		t.Error("forma ask made a commit")
	}
	if got := strings.TrimSpace(gitIn(t, folder, "status", "--porcelain")); got != "?? graph/"+a.ID+"/" {
		t.Errorf("left: %q", got)
	}
	if _, err := os.Stat(a.Folder); err != nil {
		t.Error(err)
	}
}

// Asks at once wait for one another: one question is new, the others are told it
// is there, and the graph has no error.
func TestAsksAtOnce(t *testing.T) {
	askHome(t)
	for _, change := range []map[string]any{nil, {"name": nil}} {
		dir := gameEngineCopy(t)
		file := questionFile(t, change)
		const n = 8
		answers := make([]askedAnswer, n)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range answers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, out, _ := run("ask", "--json", dir, file)
				_ = json.Unmarshal([]byte(out), &answers[i])
			}()
		}
		close(start)
		wg.Wait()
		added := 0
		for _, a := range answers {
			if a.ID == "" || a.ID != answers[0].ID {
				t.Errorf("%v: %+v, not %s", change, a, answers[0].ID)
			}
			if !a.Existed {
				added++
			}
		}
		if code, out, _ := run("lint", dir); added != 1 || code != ExitOK {
			t.Errorf("%v: %d were added, lint exit %d %s", change, added, code, out)
		}
	}
}

// The lock is the home's, which the other commands that lock a graph take, and
// it is held from before the graph is read.
func TestAskWaitsForTheHomesLock(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	file := questionFile(t, nil)
	h, err := project.DefaultHome()
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := h.Lock()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		code, _, _ := run("ask", dir, file)
		done <- code
	}()
	select {
	case <-done:
		t.Error("asked while the lock was held")
		unlock()
		return
	case <-time.After(500 * time.Millisecond):
	}
	unlock()
	if code := <-done; code != ExitOK {
		t.Errorf("exit %d", code)
	}
}

// A question that a person wrote under another node, or that was moved there, is
// the question that is there.
func TestAskFindsAQuestionUnderAnotherNode(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	const id = "Q-01a27fdb-b6e4-71fe-8370-f0a67aaffb31"
	addNode(t, dir, id, "question", "zero-length", "engine", map[string]any{
		"status": "open", "about": []any{"@engine.math.vector"}, "options": []any{"none", "up"},
		"recommend": "none", "undo": "cheap",
	}, "What is the direction of a zero vector?\n")
	before := graphBytes(t, dir)
	a := askJSON(t, ExitOK, dir, questionFile(t, nil))
	if a.ID != id || !a.Existed || a.Name != "engine.zero-length" || !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Errorf("%+v", a)
	}
	// with other content the name is free under the product
	if a := askJSON(t, ExitOK, dir, questionFile(t, map[string]any{"text": "Other?"})); a.Existed || a.Name != "zero-length" {
		t.Errorf("other content: %+v", a)
	}
}

// The order of about, and newlines at the end of the text, are no other content.
func TestAskAgainInAnotherSpelling(t *testing.T) {
	askHome(t)
	dir := gameEngineCopy(t)
	// stored as given, which here is not the order of the IDs
	given := []any{"engine.math.vector", "engine.ecs.storage"}
	if idOf(t, dir, "engine.math.vector") < idOf(t, dir, "engine.ecs.storage") {
		slices.Reverse(given)
	}
	two := map[string]any{"about": given}
	turned := slices.Clone(given)
	slices.Reverse(turned)
	first := askJSON(t, ExitOK, dir, questionFile(t, two))
	for _, change := range []map[string]any{
		{"about": turned},
		{"about": two["about"], "text": "What is the direction of a zero vector?"},
		{"about": two["about"], "text": "What is the direction of a zero vector?\n\n", "name": nil},
	} {
		if a := askJSON(t, ExitOK, dir, questionFile(t, change)); a.ID != first.ID || !a.Existed {
			t.Errorf("%v: %+v", change, a)
		}
	}
}
