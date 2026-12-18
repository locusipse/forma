package arch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/testutil"
)

const (
	prodID  = "PROD-01a27f54-e1b5-7701-8000-000000000001"
	sysID   = "SYS-01a27f54-e1b5-7702-8000-000000000002"
	svcID   = "SVC-01a27f54-e1b5-7703-8000-000000000003"
	libID   = "LIB-01a27f54-e1b5-7704-8000-000000000004"
	dmID    = "DM-01a27f54-e1b5-7705-8000-000000000005"
	featID  = "FEAT-01a27f54-e1b5-7706-8000-000000000006"
	outID   = "OUT-01a27f54-e1b5-7707-8000-000000000007"
	adrID   = "ADR-01a27f54-e1b5-7708-8000-000000000008"
	cliID   = "CLI-01a27f54-e1b5-770c-8000-00000000000c"
	qID     = "Q-01a27f54-e1b5-770a-8000-00000000000a"
	propID  = "PROP-01a27f54-e1b5-770b-8000-00000000000b"
	validGr = "testdata/manifest/valid/graph"
)

// copyGraph copies the valid graph into a temporary folder and returns its path.
func copyGraph(t *testing.T) string {
	t.Helper()
	return testutil.Copy(t, validGr)
}

// edit changes the manifest of the node with the ID and writes it back.
func edit(t *testing.T, graph, id string, change func(m map[string]any)) {
	t.Helper()
	file := filepath.Join(graph, id, NodeManifestFile)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	b, err = json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func load(t *testing.T, graph string) (*Graph, string) {
	t.Helper()
	g, problems, err := Load(graph)
	if err != nil {
		t.Fatal(err)
	}
	return g, messages(problems)
}

// folderNames lists the folders of a graph folder.
func folderNames(t *testing.T, graph string) []string {
	t.Helper()
	entries, err := os.ReadDir(graph)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func mustResolve(t *testing.T, g *Graph, ref string) *Node {
	t.Helper()
	n, err := g.Resolve(ref)
	if err != nil {
		t.Fatalf("resolve %q: %v", ref, err)
	}
	return n
}

func TestFoldersValidGraph(t *testing.T) {
	g, problems := load(t, validGr)
	if problems != "" {
		t.Fatalf("the valid graph has problems:\n%s", problems)
	}
	if len(g.Nodes) != 12 {
		t.Fatalf("read %d nodes, want 12", len(g.Nodes))
	}
	for id, path := range map[string]string{
		prodID: "lending-desk", sysID: "catalog", svcID: "catalog.store", dmID: "catalog.store.model",
		libID: "catalog.isbn", featID: "catalog.search", cliID: "catalog.desk", outID: "mailer", adrID: "catalog.use-sqlite", propID: "catalog.add-reservations", qID: "reminder-timing",
	} {
		n := g.ByID(id)
		if n == nil || n.Path != path {
			t.Errorf("%s: want the name %q, got %+v", id, path, n)
		}
	}
	if p := g.ByID(svcID).Parent; p == nil || p.ID != sysID {
		t.Errorf("the store's parent is %v", p)
	}
	// the children are in the order of the graph: the order the nodes were minted
	var kids []string
	for _, k := range g.ByID(prodID).Children {
		kids = append(kids, k.ID)
	}
	var want []string
	for _, n := range g.Nodes {
		if n.Parent != nil && n.Parent.ID == prodID {
			want = append(want, n.ID)
		}
	}
	if len(kids) != 3 || strings.Join(kids, " ") != strings.Join(want, " ") {
		t.Errorf("the product's children: %v, want %v", kids, want)
	}
}

// A record's full name follows its parent, the scope it was written in.
func TestFoldersRecordNameFollowsItsScope(t *testing.T) {
	graph := copyGraph(t)
	g, problems := load(t, graph)
	if problems != "" {
		t.Fatal(problems)
	}
	if n := mustResolve(t, g, "catalog.use-sqlite"); n.ID != adrID {
		t.Errorf("catalog.use-sqlite is %s", n.ID)
	}
	edit(t, graph, adrID, func(m map[string]any) { m["parent"] = prodID })
	g, problems = load(t, graph)
	if problems != "" {
		t.Fatal(problems)
	}
	if n := mustResolve(t, g, "use-sqlite"); n.ID != adrID || n.Path != "use-sqlite" {
		t.Errorf("a record under the product: %+v", n)
	}
	if _, err := g.Resolve("catalog.use-sqlite"); err == nil {
		t.Error("the old full name still finds the record")
	}
}

func TestFoldersProductAddsNoSegment(t *testing.T) {
	g, _ := load(t, validGr)
	if n := mustResolve(t, g, "catalog"); n.ID != sysID {
		t.Errorf("catalog is %s", n.ID)
	}
	if n := mustResolve(t, g, "lending-desk"); n.ID != prodID {
		t.Errorf("the product answers to its own name: %s", n.ID)
	}
	if _, err := g.Resolve("lending-desk.catalog"); err == nil {
		t.Error("the product is no segment of a full name")
	}
}

// Moving a node under another parent changes one field and moves no folder.
func TestFoldersReparentChangesOneField(t *testing.T) {
	graph := copyGraph(t)
	before := folderNames(t, graph)
	g, _ := load(t, graph)
	if p := g.ByID(libID).Parent; p == nil || p.ID != sysID {
		t.Fatalf("the library starts under the system: %v", p)
	}

	edit(t, graph, libID, func(m map[string]any) { m["parent"] = svcID })

	if after := folderNames(t, graph); strings.Join(after, " ") != strings.Join(before, " ") {
		t.Errorf("a folder moved:\nbefore %v\nafter  %v", before, after)
	}
	g, problems := load(t, graph)
	if problems != "" {
		t.Fatalf("problems after the move:\n%s", problems)
	}
	lib := g.ByID(libID)
	if lib.Parent == nil || lib.Parent.ID != svcID {
		t.Fatalf("the library's parent is %v, want %s", lib.Parent, svcID)
	}
	if lib.Path != "catalog.store.isbn" {
		t.Errorf("the library's full name is %q", lib.Path)
	}
	if n := mustResolve(t, g, "catalog.store.isbn"); n.ID != libID {
		t.Errorf("the new name finds %s", n.ID)
	}
	if _, err := g.Resolve("catalog.isbn"); err == nil {
		t.Error("the old name still finds a node")
	}
	for _, c := range g.ByID(sysID).Children {
		if c.ID == libID {
			t.Error("the old parent still lists the node")
		}
	}
	found := false
	for _, c := range g.ByID(svcID).Children {
		found = found || c.ID == libID
	}
	if !found {
		t.Error("the new parent does not list the node")
	}
}

// Renaming a node changes the name field and moves no folder, and the full
// names of the nodes below it follow.
func TestFoldersRenameMovesNoFolder(t *testing.T) {
	graph := copyGraph(t)
	before := folderNames(t, graph)

	edit(t, graph, svcID, func(m map[string]any) { m["name"] = "shelf" })

	if after := folderNames(t, graph); strings.Join(after, " ") != strings.Join(before, " ") {
		t.Errorf("a folder moved:\nbefore %v\nafter  %v", before, after)
	}
	g, problems := load(t, graph)
	if problems != "" {
		t.Fatalf("problems after the rename:\n%s", problems)
	}
	if n := mustResolve(t, g, "catalog.shelf"); n.ID != svcID {
		t.Errorf("the new name finds %s", n.ID)
	}
	if n := mustResolve(t, g, "catalog.shelf.model"); n.ID != dmID {
		t.Errorf("a child's name follows: %s", n.ID)
	}
	if _, err := g.Resolve("catalog.store"); err == nil {
		t.Error("the old name still finds a node")
	}
	if n := mustResolve(t, g, svcID[len(svcID)-8:]); n.ID != svcID {
		t.Errorf("the ID ending still finds the node: %s", n.ID)
	}
}

func TestFoldersResolve(t *testing.T) {
	g, _ := load(t, validGr)
	for ref, want := range map[string]string{
		"catalog.store":               svcID,
		"SVC-" + svcID[len(svcID)-8:]: svcID,
		"000000000003":                svcID,
		"svc-000000000003":            svcID,
		"catalog.use-sqlite":          adrID,
	} {
		if n := mustResolve(t, g, ref); n.ID != want {
			t.Errorf("%q finds %s, want %s", ref, n.ID, want)
		}
	}
	if _, err := g.Resolve("nothing"); err == nil {
		t.Error("an unknown reference found a node")
	}
	twin := "LIB-01a27f54-e1b5-7704-8000-000000000003"
	two := copyGraph(t)
	testutil.Write(t, two, map[string]string{twin + "/node.json": `{"forma":"node","version":1,"id":"` + twin +
		`","kind":"library","name":"twin","files":[]}`})
	g2, _ := load(t, two)
	if _, err := g2.Resolve("000000000003"); err == nil || !strings.Contains(err.Error(), "ends 2 IDs") {
		t.Errorf("an ending shared by two nodes: %v", err)
	}
	if n := mustResolve(t, g2, "lib-000000000003"); n.ID != twin {
		t.Errorf("the prefix tells them apart: %s", n.ID)
	}
	// A text that fits a name and an ID ending means the name.
	graph := copyGraph(t)
	edit(t, graph, outID, func(m map[string]any) { m["name"] = "000000000003" })
	g, _ = load(t, graph)
	if n := mustResolve(t, g, "000000000003"); n.ID != outID {
		t.Errorf("a name beats an ending: %s", n.ID)
	}
}

func TestFoldersLintRules(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, graph string)
		code   string
		field  string
	}{
		{"two siblings share a name", func(t *testing.T, graph string) {
			edit(t, graph, libID, func(m map[string]any) { m["parent"] = svcID; m["name"] = "model" })
		}, "duplicate-name", "name"},
		{"a child of the product shares a name with a record", func(t *testing.T, graph string) {
			edit(t, graph, qID, func(m map[string]any) { m["name"] = "catalog" })
		}, "duplicate-name", "name"},
		{"the product shares a name with a system", func(t *testing.T, graph string) {
			edit(t, graph, sysID, func(m map[string]any) { m["name"] = "lending-desk" })
		}, "duplicate-name", "name"},
		{"no product", func(t *testing.T, graph string) {
			if err := os.RemoveAll(filepath.Join(graph, prodID)); err != nil {
				t.Fatal(err)
			}
		}, "no-product", ""},
		{"two products", func(t *testing.T, graph string) {
			other := "PROD-01a27f54-e1b5-7701-8000-0000000000ff"
			if err := os.MkdirAll(filepath.Join(graph, other), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.Write(t, graph, map[string]string{other + "/node.json": `{"forma":"node","version":1,"id":"` + other +
				`","kind":"product","name":"second","files":[]}`})
		}, "many-products", "kind"},
		{"the product has a parent", func(t *testing.T, graph string) {
			edit(t, graph, prodID, func(m map[string]any) { m["parent"] = sysID })
		}, "schema", "parent"},
		{"a system has no parent", func(t *testing.T, graph string) {
			edit(t, graph, sysID, func(m map[string]any) { delete(m, "parent") })
		}, "folder", "parent"},
		{"a service has no parent", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) { delete(m, "parent") })
		}, "folder", "parent: a service has no parent"},
		{"a feature has no parent", func(t *testing.T, graph string) {
			edit(t, graph, featID, func(m map[string]any) { delete(m, "parent") })
		}, "folder", "parent: a feature has no parent"},
		{"a decision has no parent", func(t *testing.T, graph string) {
			edit(t, graph, adrID, func(m map[string]any) { delete(m, "parent") })
		}, "folder", "parent: a decision has no parent"},
		{"a question has no parent", func(t *testing.T, graph string) {
			edit(t, graph, qID, func(m map[string]any) { delete(m, "parent") })
		}, "folder", "parent: a question has no parent"},
		{"a proposal has no parent", func(t *testing.T, graph string) {
			edit(t, graph, propID, func(m map[string]any) { delete(m, "parent") })
		}, "folder", "parent: a proposal has no parent"},
		{"a parent whose folder is left out for its own problems", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) { m["colour"] = "red" })
		}, "folder", "parent: the parent " + svcID + " is left out"},
		{"the product is parked", func(t *testing.T, graph string) {
			edit(t, graph, prodID, func(m map[string]any) { m["status"] = "parked" })
		}, "parked-product", "status"},
		{"a system under a system", func(t *testing.T, graph string) {
			other := "SYS-01a27f54-e1b5-7702-8000-0000000000ff"
			testutil.Write(t, graph, map[string]string{other + "/node.json": `{"forma":"node","version":1,"id":"` + other +
				`","kind":"system","name":"inner","parent":"` + sysID + `","files":[]}`})
		}, "folder", "parent"},
		{"an outside node under a system", func(t *testing.T, graph string) {
			edit(t, graph, outID, func(m map[string]any) { m["parent"] = sysID })
		}, "folder", "parent: an outside node takes the product as its parent, not the system " + sysID},
		{"an outside node has no parent", func(t *testing.T, graph string) {
			edit(t, graph, outID, func(m map[string]any) { delete(m, "parent") })
		}, "folder", "parent"},
		{"a parent that does not exist", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) { m["parent"] = "SYS-01a27f54-e1b5-7702-8000-0000000000ee" })
		}, "unknown-reference", "parent"},
		{"a record as a parent", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) { m["parent"] = adrID })
		}, "folder", "parent"},
		{"parents that lead round", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) { m["parent"] = dmID })
		}, "folder", "parent"},
		{"a requirement names an ID that does not exist", func(t *testing.T, graph string) {
			edit(t, graph, featID, func(m map[string]any) {
				m["requires"] = []any{map[string]any{"node": "SVC-01a27f54-e1b5-7703-8000-0000000000ee"}}
			})
		}, "unknown-reference", "requires[0].node"},
		{"a record is about an ID that does not exist", func(t *testing.T, graph string) {
			edit(t, graph, adrID, func(m map[string]any) { m["about"] = []any{"SVC-01a27f54-e1b5-7703-8000-0000000000ee"} })
		}, "unknown-reference", "about[0]"},
		{"a decision supersedes an ID that does not exist", func(t *testing.T, graph string) {
			edit(t, graph, adrID, func(m map[string]any) { m["supersedes"] = "ADR-01a27f54-e1b5-7708-8000-0000000000ee" })
		}, "unknown-reference", "supersedes"},
		{"a feature is required", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) {
				m["requires"] = []any{map[string]any{"node": featID, "uses": []any{map[string]any{"name": "x"}}}}
			})
		}, "wrong-kind", "requires[0].node"},
		{"a part of another node is required from outside it", func(t *testing.T, graph string) {
			edit(t, graph, featID, func(m map[string]any) { m["requires"] = []any{map[string]any{"node": dmID}} })
		}, "nested-reach", "requires[0].node"},
		{"an active node requires a parked one", func(t *testing.T, graph string) {
			edit(t, graph, libID, func(m map[string]any) { m["status"] = "parked" })
		}, "parked-reference", "requires[0].node"},
		{"a type that no node exposes", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) {
				m["exposes"] = []any{map[string]any{"names": []any{"find-book"}, "gives": "Shelf"}}
			})
		}, "unknown-type", "exposes[0].gives"},
		{"a name is a dotted path", func(t *testing.T, graph string) {
			edit(t, graph, svcID, func(m map[string]any) { m["name"] = "catalog.store" })
		}, "schema", "name"},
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

// A node whose parent did not link is reported for that and not also for
// a name it shares with a node at the top of the graph.
func TestFoldersNoDuplicateNameForAnUnlinkedParent(t *testing.T) {
	graph := copyGraph(t)
	// a root node named like the library, and the library under a parent that
	// is left out of the graph for its own problem
	edit(t, graph, outID, func(m map[string]any) { m["name"] = "isbn" })
	edit(t, graph, sysID, func(m map[string]any) { m["colour"] = "red" })
	_, problems := load(t, graph)
	if strings.Contains(problems, "already used") {
		t.Errorf("a duplicate name is reported for a node whose parent did not link:\n%s", problems)
	}
	if !strings.Contains(problems, "parent: the parent "+sysID+" is left out") {
		t.Errorf("the unlinked parent is not reported:\n%s", problems)
	}
}

// A node that sits on a cycle of parents still gets a name, and the graph
// is still returned for the commands that print it.
func TestFoldersCycleTerminates(t *testing.T) {
	graph := copyGraph(t)
	edit(t, graph, svcID, func(m map[string]any) { m["parent"] = dmID })
	g, problems := load(t, graph)
	if !strings.Contains(problems, "lead back to the node itself") {
		t.Errorf("a cycle is reported:\n%s", problems)
	}
	if n := g.ByID(svcID); n == nil || n.Path == "" {
		t.Errorf("a node on a cycle has no name: %+v", n)
	}
}

// Parking a node parks what is nested under it, and a requirement from an
// active node to a parked one is an error, whether the node is parked by its
// own status or by a parent's.
func TestFoldersParkingCascades(t *testing.T) {
	graph := copyGraph(t)
	edit(t, graph, sysID, func(m map[string]any) { m["status"] = "parked" })
	g, ps, err := Load(graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{sysID, svcID, libID, dmID, featID, adrID} {
		if !g.ByID(id).Parked() {
			t.Errorf("%s is under the parked system and is not parked", id)
		}
	}
	for _, id := range []string{prodID, outID, qID} {
		if g.ByID(id).Parked() {
			t.Errorf("%s is not under the system and is parked", id)
		}
	}
	if g.ByID(svcID).OwnParked() {
		t.Error("the store's own status is not parked")
	}
	for _, p := range ps {
		if p.Severity == diag.Error {
			t.Errorf("everything that requires a parked node is parked with it, and still: %v", p)
		}
		if p.Severity == diag.Warning {
			t.Errorf("a parked node has no gaps: %v", p)
		}
	}

	// a node outside the parked one that requires into it fails
	edit(t, graph, sysID, func(m map[string]any) { m["status"] = "active" })
	edit(t, graph, svcID, func(m map[string]any) { m["status"] = "parked" })
	_, ps, _ = Load(graph)
	found := false
	for _, p := range ps {
		found = found || (p.Code == "parked-reference" && strings.Contains(p.Loc.File, featID))
	}
	if !found {
		t.Errorf("the feature requires the parked store and is active:\n%s", messages(ps))
	}
}

func TestIsGraphFolderAndDir(t *testing.T) {
	if !IsGraphFolder(validGr) {
		t.Error("the valid graph holds node folders")
	}
	if IsGraphFolder(t.TempDir()) {
		t.Error("an empty folder is no graph folder")
	}
	project := t.TempDir()
	graph := filepath.Join(project, "graph")
	testutil.Write(t, graph, map[string]string{"x/node.json": "{}"})
	if dir, err := Dir(project); err != nil || dir != graph {
		t.Errorf("the project's graph: %q %v", dir, err)
	}
	if dir, err := Dir(graph); err != nil || dir != graph {
		t.Errorf("the graph folder itself: %q %v", dir, err)
	}
	if _, err := Dir(t.TempDir()); err == nil {
		t.Error("an empty folder has no graph")
	}
}

// A .kdl file whose name starts with a dot is one the program ignores in a
// graph folder, so it draws no kdl-files warning; one that is not hidden does,
// and the message agrees in number with the files it counts.
func TestKDLFilesIgnoreDotNamesAndAgreeInNumber(t *testing.T) {
	graph := copyGraph(t)
	if err := os.WriteFile(filepath.Join(graph, ".old.kdl"), []byte("node\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, msgs := load(t, graph); strings.Contains(msgs, "kdl-files") || strings.Contains(msgs, ".kdl file") {
		t.Errorf("a dot-named .kdl file drew a warning:\n%s", msgs)
	}
	if n := kdlFiles(graph); n != 0 {
		t.Errorf("kdlFiles counted %d dot-named files", n)
	}

	if err := os.WriteFile(filepath.Join(graph, "atlas.kdl"), []byte("node\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, problems, err := Load(graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Code == "kdl-files" && (!strings.Contains(p.Msg, "1 .kdl file,") || !strings.Contains(p.Msg, "convert it with")) {
			t.Errorf("kdl-files message for one file: %q", p.Msg)
		}
	}
	if err := os.WriteFile(filepath.Join(graph, "engine.kdl"), []byte("node\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, problems, _ = Load(graph)
	for _, p := range problems {
		if p.Code == "kdl-files" && (!strings.Contains(p.Msg, "2 .kdl files") || !strings.Contains(p.Msg, "convert them with")) {
			t.Errorf("kdl-files message for two files: %q", p.Msg)
		}
	}
}

const noID = `{
  "forma": "node",
  "version": 1,
  "kind": "service",
  "name": "ledger",
  "parent": "` + sysID + `",
  "files": []
}
`

func TestFormatMintsAnIDAndNamesTheFolderByIt(t *testing.T) {
	graph := copyGraph(t)
	testutil.Write(t, graph, map[string]string{"new-service/node.json": noID, "new-service/extra.md": "text\n"})
	// the file is unlisted; give it a place so the graph still lints
	b := strings.Replace(noID, `"files": []`, `"files": [{"path": "extra.md", "type": "prose"}]`, 1)
	testutil.Write(t, graph, map[string]string{"new-service/node.json": b})
	before := folderNames(t, graph)

	minted, problems, err := Format(graph, false)
	if err != nil || len(problems) > 0 {
		t.Fatalf("format: %v %v", err, problems)
	}
	if len(minted) != 1 || !strings.HasPrefix(minted[0].ID, "SVC-") {
		t.Fatalf("minted %+v", minted)
	}
	id := minted[0].ID
	if _, _, ok := ParseID(id); !ok {
		t.Errorf("%q is no ID", id)
	}
	after := folderNames(t, graph)
	want := append(append([]string{}, before...), id)
	want = removeName(want, "new-service")
	sort.Strings(want)
	if strings.Join(after, " ") != strings.Join(want, " ") {
		t.Errorf("folders after:\n%v\nwant\n%v", after, want)
	}
	got, err := os.ReadFile(filepath.Join(graph, id, NodeManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	// nothing but the ID line was added
	wantText := strings.Replace(b, `"version": 1,`, `"version": 1,`+"\n  "+`"id": "`+id+`",`, 1)
	if string(got) != wantText {
		t.Errorf("manifest:\n%s\nwant:\n%s", got, wantText)
	}
	if _, err := os.Stat(filepath.Join(graph, id, "extra.md")); err != nil {
		t.Errorf("the folder's files went with it: %v", err)
	}
	g, ps, err := Load(graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Severity == diag.Error {
			t.Errorf("the formatted graph does not lint:\n%s", messages(ps))
			break
		}
	}
	if n := mustResolve(t, g, "catalog.ledger"); n.ID != id {
		t.Errorf("the new node is %s", n.ID)
	}
	// a second run has nothing to do
	if again, _, _ := Format(graph, false); len(again) != 0 {
		t.Errorf("a second run minted %+v", again)
	}
}

func removeName(list []string, name string) []string {
	var out []string
	for _, s := range list {
		if s != name {
			out = append(out, s)
		}
	}
	return out
}

func TestFormatCheckWritesNothing(t *testing.T) {
	graph := t.TempDir()
	testutil.Write(t, graph, map[string]string{"draft/node.json": noID})
	minted, _, err := Format(graph, true)
	if err != nil || len(minted) != 1 {
		t.Fatalf("check: %v %+v", err, minted)
	}
	if b, _ := os.ReadFile(filepath.Join(graph, "draft", NodeManifestFile)); string(b) != noID {
		t.Errorf("check changed the manifest:\n%s", b)
	}
	if _, err := os.Stat(minted[0].Dir); err == nil {
		t.Error("check renamed the folder")
	}
}

func TestFormatLeavesNodesWithAnIDAlone(t *testing.T) {
	graph := copyGraph(t)
	// a node with an ID in a folder that is not named by it is lint's to report
	if err := os.Rename(filepath.Join(graph, svcID), filepath.Join(graph, "store")); err != nil {
		t.Fatal(err)
	}
	minted, problems, err := Format(graph, false)
	if err != nil || len(minted) != 0 || len(problems) != 0 {
		t.Errorf("format touched a node with an ID: %v %v %v", minted, problems, err)
	}
	if _, err := os.Stat(filepath.Join(graph, "store", NodeManifestFile)); err != nil {
		t.Errorf("the folder moved: %v", err)
	}
}

func TestFormatKeepsTheManifestsLayout(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"compact":            {`{"forma":"node","version":1,"kind":"library","name":"x","files":[]}`, `{"forma":"node","version":1,"id": "@","kind":"library","name":"x","files":[]}`},
		"tabs":               {"{\n\t\"forma\": \"node\",\n\t\"version\": 1 ,\n\t\"kind\": \"library\"\n}", "{\n\t\"forma\": \"node\",\n\t\"version\": 1,\n\t\"id\": \"@\" ,\n\t\"kind\": \"library\"\n}"},
		"version is last":    {"{\n  \"kind\": \"library\",\n  \"version\": 1\n}\n", "{\n  \"kind\": \"library\",\n  \"version\": 1,\n  \"id\": \"@\"\n}\n"},
		"no version":         {"{\n  \"kind\": \"library\"\n}\n", "{\n  \"id\": \"@\",\n  \"kind\": \"library\"\n}\n"},
		"a comment-like key": {"{\n  \"name\": \"version\",\n  \"kind\": \"library\"\n}\n", "{\n  \"id\": \"@\",\n  \"name\": \"version\",\n  \"kind\": \"library\"\n}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := insertID([]byte(c.in), "@")
			if !ok || string(got) != c.want {
				t.Errorf("got %q\nwant %q", got, c.want)
			}
		})
	}
	if _, ok := insertID([]byte("{}"), "@"); ok {
		t.Error("an empty object has no key to put an ID before")
	}
}

func TestFormatReportsWhatItCannotMint(t *testing.T) {
	graph := t.TempDir()
	testutil.Write(t, graph, map[string]string{
		"a/node.json":  `{"forma":"node","version":1,"name":"x","files":[]}`,
		"b/node.json":  `{"forma":"node","version":1,"kind":"gizmo","name":"x","files":[]}`,
		"c/node.json":  "not json",
		".d/node.json": `{"kind":"library"}`,
	})
	minted, problems, err := Format(graph, false)
	if err != nil || len(minted) != 0 || len(problems) != 3 {
		t.Fatalf("%v %v\n%s", err, minted, messages(problems))
	}
}

// The gaps are warnings: a node with nothing to check, a component with no
// pattern, a requirement that uses nothing, a use the node does not expose.
func TestFoldersGapsAreWarnings(t *testing.T) {
	graph := copyGraph(t)
	edit(t, graph, libID, func(m map[string]any) {
		delete(m, "pattern")
		delete(m, "invariants")
	})
	edit(t, graph, svcID, func(m map[string]any) {
		m["requires"] = []any{
			map[string]any{"node": libID},
			map[string]any{"node": libID, "uses": []any{map[string]any{"name": "parse-isbn"}, map[string]any{"name": "nothing"}}},
		}
	})
	_, ps, err := Load(graph)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"no-evals":    "catalog.isbn",
		"no-pattern":  "catalog.isbn",
		"no-contract": `requires "catalog.isbn" names nothing it uses`,
		"unexposed":   `"catalog.isbn" does not expose "nothing"`,
	}
	for _, p := range ps {
		if p.Severity != diag.Warning {
			t.Errorf("only warnings are expected: %v", p)
			continue
		}
		if w, ok := want[p.Code]; ok && strings.Contains(p.Msg, w) {
			delete(want, p.Code)
		} else {
			t.Errorf("unexpected warning: %v", p)
		}
	}
	for code := range want {
		t.Errorf("no %s warning", code)
	}
}
