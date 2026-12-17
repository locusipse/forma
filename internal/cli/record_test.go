package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A second decision, so the first can be superseded by it.
const secondDecision = `
node "pooled-storage" kind="decision" status="accepted" id="ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb29" {
    about "engine.ecs.storage"
    text "Storage is pooled."
}
`

// recordProject is the game engine example with a second decision.
func recordProject(t *testing.T) string {
	t.Helper()
	dir := gameEngineCopy(t)
	path := filepath.Join(dir, "graph", "engine.kdl")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, secondDecision...), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func graphBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	files, err := filepath.Glob(filepath.Join(dir, "graph", "*.kdl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no graph files in %s: %v", dir, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = string(b)
	}
	return out
}

// differing returns the lines that differ between two texts that differ only
// in lines changed or inserted: the old lines that are gone and the new lines.
func differing(old, new string) (gone, added []string) {
	have := map[string]int{}
	for _, l := range strings.Split(old, "\n") {
		have[l]++
	}
	for _, l := range strings.Split(new, "\n") {
		if have[l] > 0 {
			have[l]--
		} else {
			added = append(added, l)
		}
	}
	for _, l := range strings.Split(old, "\n") {
		if have[l] > 0 {
			have[l]--
			gone = append(gone, l)
		}
	}
	return gone, added
}

func TestRecordMoves(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		gone, want []string // the lines of the file that go and come, trimmed
	}{
		{"an open question is answered", []string{"engine.table-allocator", "answered"},
			[]string{`node "table-allocator" kind="question" status="open" undo="cheap" id="Q-01a27fdb-b6e4-71ec-996e-450f8521b4ce" {`},
			[]string{`node "table-allocator" kind="question" status="answered" undo="cheap" id="Q-01a27fdb-b6e4-71ec-996e-450f8521b4ce" {`}},
		{"an open proposal is accepted", []string{"engine.promote-the-ecs", "accepted"},
			[]string{`node "promote-the-ecs" kind="proposal" status="open" id="PROP-01a27fdb-b6e4-71ed-b427-3003c0314a32" {`},
			[]string{`node "promote-the-ecs" kind="proposal" status="accepted" id="PROP-01a27fdb-b6e4-71ed-b427-3003c0314a32" {`}},
		{"an open proposal is rejected", []string{"engine.promote-the-ecs", "rejected"},
			[]string{`node "promote-the-ecs" kind="proposal" status="open" id="PROP-01a27fdb-b6e4-71ed-b427-3003c0314a32" {`},
			[]string{`node "promote-the-ecs" kind="proposal" status="rejected" id="PROP-01a27fdb-b6e4-71ed-b427-3003c0314a32" {`}},
		{"an accepted decision is superseded", []string{"--by", "engine.archetype-storage", "engine.pooled-storage", "superseded"},
			[]string{`node "pooled-storage" kind="decision" status="accepted" id="ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb29" {`},
			[]string{`node "pooled-storage" kind="decision" status="superseded" id="ADR-01a27fdb-b6e4-71fe-8370-f0a67aaffb29" {`,
				`    superseded-by "engine.archetype-storage"`}},
		{"a reference by the ending of its ID", []string{"4ce", "answered"},
			[]string{`node "table-allocator" kind="question" status="open" undo="cheap" id="Q-01a27fdb-b6e4-71ec-996e-450f8521b4ce" {`},
			[]string{`node "table-allocator" kind="question" status="answered" undo="cheap" id="Q-01a27fdb-b6e4-71ec-996e-450f8521b4ce" {`}},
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
			for name, was := range before {
				if after[name] == was {
					continue
				}
				if name != "engine.kdl" {
					t.Errorf("%s changed", name)
				}
				gone, added := differing(was, after[name])
				if strings.Join(gone, "\n") != strings.Join(tt.gone, "\n") || strings.Join(added, "\n") != strings.Join(tt.want, "\n") {
					t.Errorf("lines gone\n%s\nlines added\n%s\nwant gone\n%s\nwant added\n%s",
						strings.Join(gone, "\n"), strings.Join(added, "\n"), strings.Join(tt.gone, "\n"), strings.Join(tt.want, "\n"))
				}
			}
			if after["engine.kdl"] == before["engine.kdl"] {
				t.Error("the file is unchanged")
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
	edit(t, dir, `    cites "engine.archetype-storage"
    option "An arena`, `    cites "engine.archetype-storage" superseded=#true
    option "An arena`)
	edit(t, dir, `    cites "engine.archetype-storage"
    text #"""
        Lift`, `    cites "engine.archetype-storage" superseded=#true
    text #"""
        Lift`)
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
	edit(t, dir, `requires "engine.math.vector" {`, `requires "engine.math.nothing" {`)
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
