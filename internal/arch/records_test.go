package arch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const adrOldID = "ADR-01a27f54-e1b5-7709-8000-000000000009"

// The rules of the record templates that need the other nodes.
func TestFoldersRecordRules(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, graph string)
		code   string
		field  string
	}{
		{"a citation of a superseded decision does not say so", func(t *testing.T, graph string) {
			edit(t, graph, propID, func(m map[string]any) {
				m["cites"] = []any{map[string]any{"ref": adrOldID}}
			})
		}, "uncited-supersede", "cites[0]: "},
		{"a decision cites a superseded decision", func(t *testing.T, graph string) {
			edit(t, graph, adrID, func(m map[string]any) {
				m["cites"] = []any{map[string]any{"ref": adrOldID}}
			})
		}, "uncited-supersede", "cites[0]: "},
		{"a decision is replaced by a service", func(t *testing.T, graph string) {
			edit(t, graph, adrOldID, func(m map[string]any) { m["supersededBy"] = svcID })
		}, "record-template", "supersededBy: "},
		{"a decision supersedes a question", func(t *testing.T, graph string) {
			edit(t, graph, adrID, func(m map[string]any) { m["supersedes"] = qID })
		}, "record-template", "supersedes: "},
		{"a decision supersedes itself", func(t *testing.T, graph string) {
			edit(t, graph, adrID, func(m map[string]any) { m["supersedes"] = adrID })
		}, "record-template", "supersedes: a decision cannot supersede itself"},
		{"a decision is superseded by itself", func(t *testing.T, graph string) {
			edit(t, graph, adrOldID, func(m map[string]any) { m["supersededBy"] = adrOldID })
		}, "record-template", "supersededBy: a decision cannot be superseded by itself"},
		{"a record has two prose files", func(t *testing.T, graph string) {
			if err := os.WriteFile(filepath.Join(graph, adrID, "more.md"), []byte("More.\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			edit(t, graph, adrID, func(m map[string]any) {
				m["files"] = append(m["files"].([]any), map[string]any{"path": "more.md", "type": "prose"})
			})
		}, "record-template", "files[1]: a record has at most one prose file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			graph := copyGraph(t)
			c.change(t, graph)
			_, problems, err := Load(graph)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range problems {
				if p.Code == c.code && strings.HasPrefix(p.Msg, c.field) {
					return
				}
			}
			t.Errorf("want a %s problem on %q, got:\n%s", c.code, c.field, messages(problems))
		})
	}
}

// The citation of a superseded decision that says so is fine, and so is the
// citation of one that is still accepted.
func TestFoldersCitationsThatAreFine(t *testing.T) {
	graph := copyGraph(t)
	edit(t, graph, adrID, func(m map[string]any) {
		m["cites"] = []any{map[string]any{"ref": adrOldID, "superseded": true}}
	})
	edit(t, graph, propID, func(m map[string]any) {
		m["cites"] = []any{map[string]any{"ref": adrID}}
	})
	if _, problems := load(t, graph); problems != "" {
		t.Errorf("problems:\n%s", problems)
	}
}

// Moving a decision to superseded without saying so in the citations of
// others is the problem the program reports before the record moves.
func TestFoldersSupersedingACitedDecisionIsReported(t *testing.T) {
	graph := copyGraph(t)
	edit(t, graph, propID, func(m map[string]any) { m["cites"] = []any{map[string]any{"ref": adrID}} })
	edit(t, graph, adrID, func(m map[string]any) {
		m["status"] = "superseded"
		m["supersededBy"] = "ADR-01a27f54-e1b5-7709-8000-000000000009"
		delete(m, "supersedes")
	})
	_, problems := load(t, graph)
	if !strings.Contains(problems, `[uncited-supersede]`) {
		t.Errorf("problems:\n%s", problems)
	}
}

func TestFolderNodeParkedAndProse(t *testing.T) {
	graph := copyGraph(t)
	edit(t, graph, svcID, func(m map[string]any) { m["status"] = "parked" })
	edit(t, graph, featID, func(m map[string]any) { m["status"] = "parked" })
	g, problems := load(t, graph)
	if problems != "" {
		t.Fatal(problems)
	}
	if !g.ByID(svcID).Parked() || g.ByID(libID).Parked() {
		t.Error("the store is parked, and the isbn library is not")
	}
	if !g.ByID(dmID).Parked() || g.ByID(dmID).OwnParked() {
		t.Error("the model is under the store: parked, though not by its own status")
	}
	text, err := g.ByID(adrID).Prose()
	if err != nil || text != "One SQLite file answers a search by title.\n" {
		t.Errorf("prose: %q %v", text, err)
	}
	if text, err := g.ByID(adrOldID).Prose(); err != nil || text != "" {
		t.Errorf("a record with no prose file: %q %v", text, err)
	}
	if g.ByID(prodID).IsRecord() || !g.ByID(adrID).IsRecord() {
		t.Error("IsRecord")
	}
}

// The records that apply to a node are those about it and about the nodes it
// is under; a superseded decision and a settled question do not.
func TestFoldersRecordsAbout(t *testing.T) {
	graph := copyGraph(t)
	g, problems := load(t, graph)
	if problems != "" {
		t.Fatal(problems)
	}
	list := func(nodes []*Node) string {
		var out []string
		for _, n := range nodes {
			out = append(out, n.Path)
		}
		return strings.Join(out, " ")
	}
	bound, open := g.RecordsAbout(g.ByID(svcID))
	if list(bound) != "catalog.use-sqlite" || list(open) != "" {
		t.Errorf("store: bound %q open %q", list(bound), list(open))
	}
	// the proposal and the question are about the feature
	bound, open = g.RecordsAbout(g.ByID(featID))
	if list(bound) != "" || list(open) != "reminder-timing catalog.add-reservations" {
		t.Errorf("search: bound %q open %q", list(bound), list(open))
	}
	// a decision about the system binds what is under it, and about the product, all
	edit(t, graph, adrID, func(m map[string]any) { m["about"] = []any{sysID} })
	g, _ = load(t, graph)
	if bound, _ = g.RecordsAbout(g.ByID(libID)); list(bound) != "catalog.use-sqlite" {
		t.Errorf("isbn: bound %q", list(bound))
	}
	edit(t, graph, adrID, func(m map[string]any) { m["about"] = []any{prodID} })
	g, _ = load(t, graph)
	if bound, _ = g.RecordsAbout(g.ByID(outID)); list(bound) != "catalog.use-sqlite" {
		t.Errorf("mailer: bound %q", list(bound))
	}
	// settled records are not open
	edit(t, graph, qID, func(m map[string]any) { m["status"] = "answered" })
	edit(t, graph, propID, func(m map[string]any) { m["status"] = "rejected" })
	g, _ = load(t, graph)
	if _, open = g.RecordsAbout(g.ByID(featID)); list(open) != "" {
		t.Errorf("settled records are open: %q", list(open))
	}
}

// The hash of a question changes when a decision that binds it is added,
// reworded, superseded or moved elsewhere, and not when another one is.
func TestRecordHashCoversDecisions(t *testing.T) {
	graph := copyGraph(t)
	edit(t, graph, qID, func(m map[string]any) { m["about"] = []any{svcID} })
	hash := func() string {
		t.Helper()
		g, problems := load(t, graph)
		if problems != "" {
			t.Fatal(problems)
		}
		h, err := g.RecordHash(g.ByID(qID))
		if err != nil {
			t.Fatal(err)
		}
		if all, err := g.RecordHashes(); err != nil || all[qID] != h {
			t.Errorf("RecordHashes gives %q %v, and RecordHash %q", all[qID], err, h)
		}
		return h
	}
	about := func(id string) {
		edit(t, graph, adrID, func(m map[string]any) { m["about"] = []any{id} })
	}
	about(featID)
	free := hash()
	edit(t, graph, adrID, func(m map[string]any) { m["intent"] = "Another reason." })
	if hash() != free {
		t.Error("a decision about another node changed the hash")
	}
	seen := map[string]string{free: "no decision"}
	for _, step := range []struct {
		what string
		do   func()
	}{
		{"a decision on the node", func() { about(svcID) }},
		{"the same decision on the system", func() { about(sysID) }},
		{"the decision reworded", func() { edit(t, graph, adrID, func(m map[string]any) { m["intent"] = "A third reason." }) }},
	} {
		step.do()
		h := hash()
		if was, ok := seen[h]; ok {
			t.Errorf("%s has the hash of %s", step.what, was)
		}
		seen[h] = step.what
	}
	about(featID)
	edit(t, graph, adrID, func(m map[string]any) { m["intent"] = "Another reason." })
	if hash() != free {
		t.Error("the hash does not return when no decision binds the question")
	}
}

func TestHashTree(t *testing.T) {
	dir := copyGraph(t)
	h := func() string {
		s, err := HashTree(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	base := h()
	if base != h() {
		t.Fatal("two hashes of one folder differ")
	}
	if other := copyGraph(t); func() string { s, _ := HashTree(other); return s }() != base {
		t.Error("two copies of one folder differ")
	}
	for _, c := range []struct {
		name    string
		change  func()
		differs bool
	}{
		{"a dot file", func() { os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("x"), 0o644) }, false},
		{"a dot file in a node folder", func() { os.WriteFile(filepath.Join(dir, svcID, ".DS_Store"), []byte("x"), 0o644) }, false},
		{"a dot folder in a node folder", func() {
			os.MkdirAll(filepath.Join(dir, svcID, ".cache"), 0o755)
			os.WriteFile(filepath.Join(dir, svcID, ".cache", "a"), []byte("x"), 0o644)
		}, false},
		{"a byte of a prose file", func() { os.WriteFile(filepath.Join(dir, adrID, "reason.md"), []byte("Changed.\n"), 0o644) }, true},
		{"a new file", func() { os.WriteFile(filepath.Join(dir, adrID, "new.md"), []byte("x"), 0o644) }, true},
		{"a manifest", func() { edit(t, dir, svcID, func(m map[string]any) { m["intent"] = "Other." }) }, true},
	} {
		before := h()
		c.change()
		if got := h() != before; got != c.differs {
			t.Errorf("%s: hash changed = %v, want %v", c.name, got, c.differs)
		}
	}
	g, _ := load(t, dir)
	hs, err := g.ByID(svcID).Hash()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, adrID, "reason.md"), []byte("Again.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, _ := g.ByID(svcID).Hash(); again != hs {
		t.Error("a change in another node's folder changed this node's hash")
	}
}
