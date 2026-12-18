package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
