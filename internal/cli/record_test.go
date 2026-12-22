package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// recordProject is the game engine example with a second decision.
func recordProject(t *testing.T) string {
	t.Helper()
	dir := gameEngineCopy(t)
	addNode(t, dir, "ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb29", "decision", "pooled-storage", "engine",
		map[string]any{"status": "accepted", "about": []any{"@engine.ecs.storage"}}, "Storage is pooled.")
	return dir
}

// graphBytes is every file of the graph folder, by its path in it.
func graphBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	root := filepath.Join(dir, "graph")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil || len(out) == 0 {
		t.Fatalf("no graph files in %s: %v", dir, err)
	}
	return out
}

// manifestKeys reads a manifest as a generic object.
func manifestKeys(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRecordMoves(t *testing.T) {
	const (
		question  = "Q-01a27fdb-b6e4-71ec-996e-450f8521b4ce"
		proposal  = "PROP-01a27fdb-b6e4-71ed-b427-3003c0314a32"
		pooled    = "ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb29"
		archetype = "ADR-01a27fdb-b6e4-71eb-8370-f0a67aaffb28"
	)
	tests := []struct {
		name   string
		args   []string // flags, then the reference and the status
		id     string   // the record that moves
		status string
		by     string // the successor the manifest names, when there is one
	}{
		{"an open question is answered", []string{"engine.table-allocator", "answered"}, question, "answered", ""},
		{"an open proposal is accepted", []string{"engine.promote-the-ecs", "accepted"}, proposal, "accepted", ""},
		{"an open proposal is rejected", []string{"engine.promote-the-ecs", "rejected"}, proposal, "rejected", ""},
		{"an accepted decision is superseded", []string{"--by", "engine.archetype-storage", "engine.pooled-storage", "superseded"}, pooled, "superseded", archetype},
		{"a reference by the ending of its ID", []string{"4ce", "answered"}, question, "answered", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := recordProject(t)
			before := graphBytes(t, dir)
			args := append(append([]string{"record"}, tt.args[:len(tt.args)-2]...), dir, tt.args[len(tt.args)-2], tt.args[len(tt.args)-1])
			code, out, errw := run(args...)
			if code != ExitOK || errw != "" || !strings.Contains(out, tt.args[len(tt.args)-1]) {
				t.Fatalf("exit %d\n%s%s", code, out, errw)
			}
			after := graphBytes(t, dir)
			file := tt.id + "/node.json"
			for name, was := range before {
				if after[name] != was && name != file {
					t.Errorf("%s changed", name)
				}
			}
			if len(after) != len(before) {
				t.Errorf("%d files, was %d", len(after), len(before))
			}
			if after[file] == before[file] {
				t.Fatal("the manifest is unchanged")
			}
			// the status moves, a successor is named for a decision, and no other key changes
			was, now := manifestKeys(t, before[file]), manifestKeys(t, after[file])
			if now["status"] != tt.status {
				t.Errorf("status %v, want %s", now["status"], tt.status)
			}
			if tt.by != "" && now["supersededBy"] != tt.by {
				t.Errorf("supersededBy %v, want %s", now["supersededBy"], tt.by)
			}
			for _, k := range []string{"status", "supersededBy"} {
				delete(was, k)
				delete(now, k)
			}
			if !reflect.DeepEqual(was, now) {
				t.Errorf("another key changed:\nwas %v\nnow %v", was, now)
			}
			if code, out, errw := run("lint", dir); code != ExitOK || !strings.Contains(out, "0 errors, 0 warnings") || errw != "" {
				t.Errorf("the graph does not lint afterwards: exit %d\n%s%s", code, out, errw)
			}
			// the record's new status is what the view says
			code, out, errw = run("query", dir, "node", tt.args[len(tt.args)-2])
			if code != ExitOK || !strings.Contains(out, `"`+tt.args[len(tt.args)-1]+`"`) {
				t.Errorf("query node: exit %d\n%s%s", code, out, errw)
			}
		})
	}
}

// A move the kind does not allow, or a reference that is no record, is
// refused with a message, a non-zero exit and no change to any file.
func TestRecordRefusals(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		contains string
	}{
		{"a question cannot be accepted", []string{"engine.table-allocator", "accepted"}, "a question moves from open to answered"},
		{"a question cannot stay open", []string{"engine.table-allocator", "open"}, "a question moves from open to answered"},
		{"a proposal cannot be answered", []string{"engine.promote-the-ecs", "answered"}, "a proposal moves from open to accepted or rejected"},
		{"a proposal cannot be superseded", []string{"engine.promote-the-ecs", "superseded"}, "a proposal moves from open to accepted or rejected"},
		{"a decision cannot be accepted again", []string{"engine.archetype-storage", "accepted"}, "a decision moves from accepted to superseded"},
		{"a decision cannot be rejected", []string{"engine.archetype-storage", "rejected"}, "a decision moves from accepted to superseded"},
		{"an unknown status", []string{"engine.table-allocator", "closed"}, `not to "closed"`},
		{"a decision needs the one that replaces it", []string{"engine.archetype-storage", "superseded"}, "give --by <ref>"},
		{"a cited decision leaves citations that do not say so", []string{"--by", "engine.pooled-storage", "engine.archetype-storage", "superseded"}, "[uncited-supersede]"},
		{"a decision is not replaced by a proposal", []string{"--by", "engine.promote-the-ecs", "engine.archetype-storage", "superseded"}, "names another decision"},
		{"a decision is not replaced by itself", []string{"--by", "engine.archetype-storage", "engine.archetype-storage", "superseded"}, "names another decision"},
		{"by names no node", []string{"--by", "engine.nothing", "engine.archetype-storage", "superseded"}, "--by: no node"},
		{"by is for decisions", []string{"--by", "engine.pooled-storage", "engine.table-allocator", "answered"}, "--by is for a decision"},
		{"a library is no record", []string{"engine.ecs", "accepted"}, "not a record"},
		{"a feature is no record", []string{"engine.pause", "accepted"}, "not a record"},
		{"an unknown reference", []string{"engine.nothing", "answered"}, "no node is named"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := recordProject(t)
			before := graphBytes(t, dir)
			args := append([]string{"record"}, tt.args[:len(tt.args)-2]...)
			args = append(args, dir, tt.args[len(tt.args)-2], tt.args[len(tt.args)-1])
			code, out, errw := run(args...)
			if code != ExitProblems || out != "" || !strings.Contains(errw, tt.contains) {
				t.Errorf("exit %d, want %d; stdout %q stderr %q, want %q", code, ExitProblems, out, errw, tt.contains)
			}
			for name, was := range graphBytes(t, dir) {
				if was != before[name] {
					t.Errorf("%s changed", name)
				}
			}
		})
	}
}

// A decision that others cite is superseded once their citations say so.
func TestRecordSupersedesACitedDecision(t *testing.T) {
	dir := recordProject(t)
	archetype := idOf(t, dir, "engine.archetype-storage")
	for _, citing := range []string{"engine.table-allocator", "engine.promote-the-ecs"} {
		editNode(t, dir, citing, func(m map[string]any) {
			for _, c := range m["cites"].([]any) {
				if cite := c.(map[string]any); cite["ref"] == archetype {
					cite["superseded"] = true
				}
			}
		})
	}
	code, out, errw := run("record", "--by", "engine.pooled-storage", dir, "engine.archetype-storage", "superseded")
	if code != ExitOK || errw != "" || !strings.Contains(out, "accepted -> superseded") {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	if code, out, errw := run("lint", dir); code != ExitOK || !strings.Contains(out, "0 errors, 0 warnings") {
		t.Errorf("lint: exit %d\n%s%s", code, out, errw)
	}
}

func TestRecordMovesOnce(t *testing.T) {
	dir := recordProject(t)
	if code, _, errw := run("record", dir, "engine.table-allocator", "answered"); code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	before := graphBytes(t, dir)
	code, _, errw := run("record", dir, "engine.table-allocator", "answered")
	if code != ExitProblems || !strings.Contains(errw, `status "answered", which no move leaves`) {
		t.Errorf("exit %d %q", code, errw)
	}
	for name, was := range graphBytes(t, dir) {
		if was != before[name] {
			t.Errorf("%s changed", name)
		}
	}
}

// A caller that read a record moves it only while the record, and the nodes
// it is about, are what they were.
func TestRecordIfHash(t *testing.T) {
	dir := recordProject(t)
	hash := func() string {
		code, out, errw := run("query", dir, "record", "engine.table-allocator")
		if code != ExitOK {
			t.Fatal(errw)
		}
		var read struct {
			Records []struct {
				Hash  string
				About []struct{ ID, Intent string }
			}
		}
		if err := json.Unmarshal([]byte(out), &read); err != nil {
			t.Fatal(err)
		}
		return read.Records[0].Hash
	}
	first := hash()
	refused := func(what string) {
		t.Helper()
		before := graphBytes(t, dir)
		if code, _, errw := run("record", "--if-hash", first, dir, "engine.table-allocator", "answered"); code != ExitProblems ||
			!strings.Contains(errw, "changed since it was read") {
			t.Errorf("%s: exit %d %s", what, code, errw)
		}
		if !reflect.DeepEqual(before, graphBytes(t, dir)) {
			t.Errorf("%s: the refused move changed the graph", what)
		}
	}
	changeIntent(t, dir, "engine.table-allocator")
	refused("a node it is about has another intent")
	if code, _, errw := run("record", "--if-hash", hash(), dir, "engine.table-allocator", "answered"); code != ExitOK {
		t.Errorf("the hash it has: exit %d %s", code, errw)
	}
	refused("the record was settled")
}

// changeIntent rewrites the intent of the first node a record is about.
func changeIntent(t *testing.T, dir, record string) {
	t.Helper()
	_, out, _ := run("query", dir, "record", record)
	var read struct {
		Records []struct{ About []struct{ ID string } }
	}
	if err := json.Unmarshal([]byte(out), &read); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "graph", read.Records[0].About[0].ID, "node.json")
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	m := manifestKeys(t, string(src))
	m["intent"] = "Something else."
	next, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(file, next, 0o644); err != nil {
		t.Fatal(err)
	}
}

// An answer is kept on the question, word for word, and nothing else moves.
func TestRecordAnswer(t *testing.T) {
	dir := recordProject(t)
	_, out, _ := run("query", dir, "record", "engine.table-allocator")
	var read struct {
		Records []struct {
			ID      string
			Options []string
			Answer  string
		}
	}
	if err := json.Unmarshal([]byte(out), &read); err != nil {
		t.Fatal(err)
	}
	q := read.Records[0]
	before := graphBytes(t, dir)
	for _, c := range [][]string{
		{"--answer", "Neither.", dir, q.ID, "answered"},
		{"--answer", "Yes.", "--by", "pooled-storage", dir, "engine.pooled-storage", "superseded"},
	} {
		if code, _, _ := run(append([]string{"record"}, c...)...); code != ExitProblems {
			t.Errorf("%v: exit %d", c, code)
		}
	}
	if !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Error("a refused answer changed the graph")
	}
	if code, _, errw := run("record", "--answer", q.Options[0], dir, q.ID, "answered"); code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	file := q.ID + "/node.json"
	was, is := manifestKeys(t, before[file]), manifestKeys(t, graphBytes(t, dir)[file])
	was["status"], was["answer"] = "answered", q.Options[0]
	if !reflect.DeepEqual(was, is) {
		t.Errorf("the manifest is %v, want %v", is, was)
	}
	// an answer written by hand is held to the same rules
	for what, edit := range map[string]func(map[string]any){
		"an open question":   func(m map[string]any) { m["status"] = "open" },
		"not of its options": func(m map[string]any) { m["answer"] = "Neither." },
	} {
		m := manifestKeys(t, graphBytes(t, dir)[file])
		edit(m)
		next, _ := json.Marshal(m)
		bad := testutil.Copy(t, dir)
		if err := os.WriteFile(filepath.Join(bad, "graph", file), next, 0o644); err != nil {
			t.Fatal(err)
		}
		if code, _, _ := run("lint", bad); code != ExitProblems {
			t.Errorf("%s with an answer lints: exit %d", what, code)
		}
	}
}

func TestRecordUsage(t *testing.T) {
	dir := recordProject(t)
	for _, args := range [][]string{{"record"}, {"record", "engine.table-allocator"}, {"record", dir, "a", "b", "c"}} {
		if code, _, errw := run(args...); code != ExitUsage || !strings.Contains(errw, "Usage: forma record") {
			t.Errorf("%v: exit %d %q", args, code, errw)
		}
	}
	if code, _, _ := run("record", filepath.Join(dir, "none"), "x", "answered"); code != ExitUsage {
		t.Errorf("a missing project: exit %d", code)
	}
}

// A graph with lint errors is not changed.
func TestRecordRefusesAGraphWithErrors(t *testing.T) {
	dir := recordProject(t)
	vector := idOf(t, dir, "engine.math.vector")
	editNode(t, dir, "engine.math", func(m map[string]any) {
		for _, r := range m["requires"].([]any) {
			if req := r.(map[string]any); req["node"] == vector {
				req["node"] = "LIB-01a27fdb-b6e4-71ff-8000-0000000000ee"
			}
		}
	})
	before := graphBytes(t, dir)
	code, _, errw := run("record", dir, "engine.table-allocator", "answered")
	if code != ExitProblems || !strings.Contains(errw, "no record is changed") {
		t.Errorf("exit %d %q", code, errw)
	}
	for name, was := range graphBytes(t, dir) {
		if was != before[name] {
			t.Errorf("%s changed", name)
		}
	}
}

const (
	fAdr     = "ADR-01a27f54-e1b5-7708-8000-000000000008"
	fAdrOld  = "ADR-01a27f54-e1b5-7709-8000-000000000009"
	fAdrNew  = "ADR-01a27f54-e1b5-770d-8000-00000000000d"
	fQuest   = "Q-01a27f54-e1b5-770a-8000-00000000000a"
	fProp    = "PROP-01a27f54-e1b5-770b-8000-00000000000b"
	fSys     = "SYS-01a27f54-e1b5-7702-8000-000000000002"
	fService = "SVC-01a27f54-e1b5-7703-8000-000000000003"
)

// recordFolderProject is the valid folder graph with a second decision, so a
// decision can be superseded by it.
func recordFolderProject(t *testing.T) string {
	t.Helper()
	dir := testutil.Copy(t, folderGraph)
	testutil.Write(t, dir, map[string]string{"graph/" + fAdrNew + "/node.json": `{
  "forma": "node",
  "version": 1,
  "id": "` + fAdrNew + `",
  "kind": "decision",
  "name": "use-postgres",
  "parent": "` + fSys + `",
  "status": "accepted",
  "about": [
    "` + fService + `"
  ],
  "files": []
}
`})
	return dir
}

func manifestOf(t *testing.T, dir, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "graph", id, "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRecordMovesInFolders(t *testing.T) {
	tests := []struct {
		name   string
		id     string
		args   []string // before the folder: flags; after: ref, status
		ref    string
		status string
		from   string // text of the manifest that is replaced
		to     string
	}{
		{"an open question is answered", fQuest, nil, "reminder-timing", "answered",
			`"status": "open"`, `"status": "answered"`},
		{"an open proposal is accepted", fProp, nil, "catalog.add-reservations", "accepted",
			`"status": "open"`, `"status": "accepted"`},
		{"an open proposal is rejected", fProp, nil, "catalog.add-reservations", "rejected",
			`"status": "open"`, `"status": "rejected"`},
		{"a reference by the ending of its ID", fQuest, nil, "00000000000a", "answered",
			`"status": "open"`, `"status": "answered"`},
		{"an accepted decision is superseded", fAdr, []string{"--by", "catalog.use-postgres"}, "catalog.use-sqlite", "superseded",
			"\"status\": \"accepted\",\n  \"about\": [\n    \"" + fService + "\"\n  ],\n",
			"\"status\": \"superseded\",\n  \"about\": [\n    \"" + fService + "\"\n  ],\n  \"supersededBy\": \"" + fAdrNew + "\",\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := recordFolderProject(t)
			before := manifestOf(t, dir, tt.id)
			if !strings.Contains(before, tt.from) {
				t.Fatalf("the fixture lacks %q:\n%s", tt.from, before)
			}
			others := map[string]string{}
			for _, id := range []string{fAdr, fAdrOld, fAdrNew, fQuest, fProp, fSys, fService} {
				others[id] = manifestOf(t, dir, id)
			}
			args := append([]string{"record"}, tt.args...)
			args = append(args, dir, tt.ref, tt.status)
			code, out, errw := run(args...)
			if code != ExitOK || errw != "" || !strings.Contains(out, tt.status) {
				t.Fatalf("exit %d\n%s%s", code, out, errw)
			}
			// every other byte of the manifest is the same
			if got, want := manifestOf(t, dir, tt.id), strings.Replace(before, tt.from, tt.to, 1); got != want {
				t.Errorf("manifest:\n%s\nwant:\n%s", got, want)
			}
			for id, was := range others {
				if id != tt.id && manifestOf(t, dir, id) != was {
					t.Errorf("%s changed", id)
				}
			}
			if code, out, errw := run("lint", dir); code != ExitOK || !strings.Contains(out, "0 errors, 0 warnings") || errw != "" {
				t.Errorf("the graph does not lint afterwards: exit %d\n%s%s", code, out, errw)
			}
		})
	}
}

func TestRecordRefusalsInFolders(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		contains string
	}{
		{"a question cannot be accepted", []string{"reminder-timing", "accepted"}, "a question moves from open to answered"},
		{"a proposal cannot be answered", []string{"catalog.add-reservations", "answered"}, "a proposal moves from open to accepted or rejected"},
		{"a decision cannot be accepted again", []string{"catalog.use-sqlite", "accepted"}, "a decision moves from accepted to superseded"},
		{"an unknown status", []string{"reminder-timing", "closed"}, `not to "closed"`},
		{"a superseded decision stays so", []string{"--by", "catalog.use-sqlite", "catalog.plain-files", "superseded"}, "no move leaves"},
		{"a decision needs the one that replaces it", []string{"catalog.use-sqlite", "superseded"}, "give --by <ref>"},
		{"a decision is not replaced by a proposal", []string{"--by", "catalog.add-reservations", "catalog.use-sqlite", "superseded"}, "names another decision"},
		{"a decision is not replaced by itself", []string{"--by", "catalog.use-sqlite", "catalog.use-sqlite", "superseded"}, "names another decision"},
		{"by names no node", []string{"--by", "catalog.nothing", "catalog.use-sqlite", "superseded"}, "--by: no node"},
		{"by is for decisions", []string{"--by", "catalog.use-sqlite", "reminder-timing", "answered"}, "--by is for a decision"},
		{"a service is no record", []string{"catalog.store", "accepted"}, "not a record"},
		{"the product is no record", []string{"lending-desk", "accepted"}, "not a record"},
		{"an unknown reference", []string{"catalog.nothing", "answered"}, "no node is named"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := recordFolderProject(t)
			before := graphManifests(t, dir)
			args := append([]string{"record"}, tt.args[:len(tt.args)-2]...)
			args = append(args, dir, tt.args[len(tt.args)-2], tt.args[len(tt.args)-1])
			code, out, errw := run(args...)
			if code != ExitProblems || out != "" || !strings.Contains(errw, tt.contains) {
				t.Errorf("exit %d, want %d; stdout %q stderr %q, want %q", code, ExitProblems, out, errw, tt.contains)
			}
			if after := graphManifests(t, dir); after != before {
				t.Error("a file changed")
			}
		})
	}
}

func graphManifests(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	files, _ := filepath.Glob(filepath.Join(dir, "graph", "*", "node.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString(f + "\n" + string(b))
	}
	return all.String()
}

// A decision that others cite is superseded once their citations say so; a
// citation that does not say so leaves the manifest as it was.
func TestRecordSupersedesACitedDecisionInFolders(t *testing.T) {
	dir := recordFolderProject(t)
	cites := func(superseded string) string {
		return `{"forma":"node","version":1,"id":"` + fProp + `","kind":"proposal","name":"add-reservations","parent":"` + fSys +
			`","status":"open","about":["FEAT-01a27f54-e1b5-7706-8000-000000000006"],"cites":[{"ref":"` + fAdr + `"` + superseded + `}],"files":[]}`
	}
	testutil.Write(t, dir, map[string]string{"graph/" + fProp + "/node.json": cites("")})
	before := graphManifests(t, dir)
	code, out, errw := run("record", "--by", "catalog.use-postgres", dir, "catalog.use-sqlite", "superseded")
	if code != ExitProblems || out != "" || !strings.Contains(errw, "[uncited-supersede]") || !strings.Contains(errw, `"superseded": true`) ||
		!strings.Contains(errw, "is unchanged") {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	if graphManifests(t, dir) != before {
		t.Error("a file changed")
	}
	testutil.Write(t, dir, map[string]string{"graph/" + fProp + "/node.json": cites(`,"superseded":true`)})
	code, out, errw = run("record", "--by", "catalog.use-postgres", dir, "catalog.use-sqlite", "superseded")
	if code != ExitOK || errw != "" || !strings.Contains(out, "accepted -> superseded") {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("lint:\n%s", out)
	}
}

func TestRecordMovesOnceInFolders(t *testing.T) {
	dir := recordFolderProject(t)
	if code, _, errw := run("record", dir, "reminder-timing", "answered"); code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	before := graphManifests(t, dir)
	code, _, errw := run("record", dir, "reminder-timing", "answered")
	if code != ExitProblems || !strings.Contains(errw, `status "answered", which no move leaves`) {
		t.Errorf("exit %d %q", code, errw)
	}
	if graphManifests(t, dir) != before {
		t.Error("a file changed")
	}
}

// A graph with lint errors is not changed.
func TestRecordRefusesAFolderGraphWithErrors(t *testing.T) {
	dir := recordFolderProject(t)
	testutil.Write(t, dir, map[string]string{"graph/" + fService + "/extra.md": "x\n"})
	before := graphManifests(t, dir)
	code, _, errw := run("record", dir, "reminder-timing", "answered")
	if code != ExitProblems || !strings.Contains(errw, "no record is changed") {
		t.Errorf("exit %d %q", code, errw)
	}
	if graphManifests(t, dir) != before {
		t.Error("a file changed")
	}
}
