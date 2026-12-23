package arch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/testutil"
	"github.com/locusipse/forma/schema"
)

const manifestData = "testdata/manifest"

func readGraph(t *testing.T, name string) ([]*Manifest, []diag.Problem) {
	t.Helper()
	ms, problems, err := ReadNodeFolders(filepath.Join(manifestData, name, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	return ms, problems
}

// find returns the manifest of the node with the name.
func find(t *testing.T, ms []*Manifest, name string) *Manifest {
	t.Helper()
	for _, m := range ms {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("no node named %q", name)
	return nil
}

func messages(problems []diag.Problem) string {
	var b strings.Builder
	for _, p := range problems {
		b.WriteString(p.String() + "\n")
	}
	return b.String()
}

func TestManifestValidGraph(t *testing.T) {
	ms, problems := readGraph(t, "valid")
	if len(problems) > 0 {
		t.Fatalf("valid graph has problems:\n%s", messages(problems))
	}
	if len(ms) != 12 {
		t.Fatalf("read %d manifests, want 12", len(ms))
	}
	svc := find(t, ms, "store")
	if svc.Kind != "service" || svc.Class != "budget" || !svc.Flagged || len(svc.Requires) != 1 || svc.Requires[0].Uses[0].Access != "call" {
		t.Errorf("service read wrong: %+v", svc)
	}
	if b := svc.Exposes[0].Budget; b == nil || b.Measure != "Search 10,000 books" || b.Under != "200ms" || svc.Exposes[0].Fails[0] != "text" || svc.Exposes[0].Gives != "list-of Book" || len(svc.Exposes[0].Names) != 2 {
		t.Errorf("exposure read wrong: %+v", svc.Exposes[0])
	}
	if dm := find(t, ms, "model"); dm.Entities[0].Fields[0].Unique != true || dm.Entities[0].BelongsTo[0] != "Shelf" {
		t.Errorf("data model read wrong: %+v", dm.Entities)
	}
	if old := find(t, ms, "plain-files"); old.SupersededBy == "" || old.Status != "superseded" {
		t.Errorf("superseded decision read wrong: %+v", old)
	}
	if q := find(t, ms, "reminder-timing"); len(q.Options) != 2 || q.Undo != "cheap" {
		t.Errorf("question read wrong: %+v", q)
	}
	if desk := find(t, ms, "desk"); desk.Status != "parked" {
		t.Errorf("parked node read wrong: %+v", desk)
	}
	if prod := find(t, ms, "lending-desk"); prod.Parent != "" || prod.Files[0].Path != "background.md" {
		t.Errorf("product read wrong: %+v", prod)
	}
}

func TestManifestSchemaRejectionNamesFileAndField(t *testing.T) {
	_, problems := readGraph(t, "bad-field")
	if len(problems) != 1 {
		t.Fatalf("problems:\n%s", messages(problems))
	}
	p := problems[0]
	if p.Code != "schema" || filepath.Base(p.Loc.File) != "node.json" || !strings.HasPrefix(p.Msg, "bogus: ") {
		t.Errorf("want a schema problem in node.json naming the field bogus, got %s", p)
	}
	if !strings.Contains(p.Loc.File, "PROD-01a27f54-e1b5-7701-8000-000000000001") {
		t.Errorf("the problem does not name the node's folder: %s", p.Loc.File)
	}
}

// valid returns the manifest of the node of a prefix in the valid graph, with
// no files, as a map a case edits.
func valid(t *testing.T, prefix string) map[string]any {
	t.Helper()
	dirs, _ := filepath.Glob(filepath.Join(manifestData, "valid", "graph", prefix+"-*"))
	if len(dirs) != 1 {
		t.Fatalf("%d folders for %s", len(dirs), prefix)
	}
	b, err := os.ReadFile(filepath.Join(dirs[0], "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["files"] = []any{}
	return m
}

// readOne writes one manifest into a new graph folder, in a folder named by
// its ID, and reads the graph.
func readOne(t *testing.T, m map[string]any) []diag.Problem {
	t.Helper()
	id, _ := m["id"].(string)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{filepath.Join(id, "node.json"): string(b)})
	_, problems, err := ReadNodeFolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

// A budget is a measure and may have no limit.
func TestManifestBudgetWithoutUnder(t *testing.T) {
	m := valid(t, "SVC")
	m["exposes"] = []any{map[string]any{"names": []any{"x"}, "budget": map[string]any{"measure": "Read 1,000 tokens"}}}
	if problems := readOne(t, m); len(problems) > 0 {
		t.Errorf("a budget with no under has problems:\n%s", messages(problems))
	}
}

func TestManifestSchemaRules(t *testing.T) {
	set := func(k string, v any) func(map[string]any) { return func(m map[string]any) { m[k] = v } }
	drop := func(k string) func(map[string]any) { return func(m map[string]any) { delete(m, k) } }
	cases := []struct {
		name   string
		prefix string
		edit   func(map[string]any)
		want   string // "field: message", the start of the problem's text
	}{
		{"unknown key", "SVC", set("colour", "red"), "colour: is not a key of this manifest"},
		{"no name", "SVC", drop("name"), "name: is required"},
		{"dotted name", "SVC", set("name", "a.b"), "name: "},
		{"unknown kind", "SVC", set("kind", "widget"), "kind: must be one of"},
		{"version two", "SVC", set("version", 2), "version: must be 1"},
		{"version as text", "SVC", set("version", "1"), "version: must be 1"},
		{"wrong host", "SVC", set("forma", "pattern"), "forma: must be \"node\""},
		{"id of another kind", "SVC", set("kind", "library"), "id: "},
		{"id not a v7 UUID", "SVC", set("id", "SVC-1234"), "id: "},
		{"intent not a string", "SVC", set("intent", 3), "intent: must be a string, not a number"},
		{"empty intent", "SVC", set("intent", ""), "intent: must not be empty"},
		{"parent not an ID", "SVC", set("parent", "catalog"), "parent: "},
		{"unknown class", "SVC", set("class", "slow"), "class: must be one of"},
		{"state other than kept", "SVC", set("state", "lost"), "state: must be \"kept\""},
		{"flagged as text", "SVC", set("flagged", "yes"), "flagged: must be a boolean, not a string"},
		{"requires without a node", "SVC", set("requires", []any{map[string]any{"uses": []any{}}}), "requires[0].node: is required"},
		{"requires node not an ID", "SVC", set("requires", []any{map[string]any{"node": "isbn"}}), "requires[0].node: "},
		{"use without a name", "SVC", set("requires", []any{map[string]any{"node": "LIB-01a27f54-e1b5-7704-8000-000000000004", "uses": []any{map[string]any{"access": "call"}}}}), "requires[0].uses[0].name: is required"},
		{"budget with an empty under", "SVC", set("exposes", []any{map[string]any{"names": []any{"x"}, "budget": map[string]any{"measure": "m", "under": ""}}}), "exposes[0].budget.under: must not be empty"},
		{"budget without measure", "SVC", set("exposes", []any{map[string]any{"names": []any{"x"}, "budget": map[string]any{"under": "1ms"}}}), "exposes[0].budget.measure: is required"},
		{"gives as a list", "SVC", set("exposes", []any{map[string]any{"names": []any{"x"}, "gives": []any{"books"}}}), "exposes[0].gives: must be a string, not an array"},
		{"empty gives", "SVC", set("exposes", []any{map[string]any{"names": []any{"x"}, "gives": ""}}), "exposes[0].gives: must not be empty"},
		{"takes as text", "SVC", set("exposes", []any{map[string]any{"names": []any{"x"}, "takes": "title"}}), "exposes[0].takes: must be an array, not a string"},
		{"empty takes", "SVC", set("exposes", []any{map[string]any{"names": []any{"x"}, "takes": []any{}}}), "exposes[0].takes: needs at least 1 item"},
		{"exposure without names", "SVC", set("exposes", []any{map[string]any{"promise": "p"}}), "exposes[0].names: is required"},
		{"exposure with empty names", "SVC", set("exposes", []any{map[string]any{"names": []any{}}}), "exposes[0].names: needs at least 1 item"},
		{"exposure with the old name key", "SVC", set("exposes", []any{map[string]any{"names": []any{"x"}, "name": "x"}}), "exposes[0].name: is not a key of this manifest"},
		{"exposure names as text", "SVC", set("exposes", []any{map[string]any{"names": "x"}}), "exposes[0].names: must be an array, not a string"},
		{"pattern without version", "SYS", set("pattern", map[string]any{"name": "x"}), "pattern.version: is required"},
		{"invariants not a list", "SYS", set("invariants", "a"), "invariants: must be an array, not a string"},
		{"accept without then", "FEAT", set("accept", []any{map[string]any{"name": "x", "given": []any{"a"}, "when": []any{"b"}}}), "accept[0].then: is required"},
		{"accept empty given", "FEAT", set("accept", []any{map[string]any{"name": "x", "given": []any{}, "when": []any{"b"}, "then": []any{"c"}}}), "accept[0].given: needs at least 1 item"},
		{"feature without audience", "FEAT", drop("audience"), "audience: is required (kind is feature)"},
		{"feature audience unknown", "FEAT", set("audience", "all"), "audience: must be one of"},
		{"feature owns", "FEAT", set("owns", []any{"x"}), "owns: is not allowed here (kind is feature)"},
		{"service audience", "SVC", set("audience", "product"), "audience: is not allowed here"},
		{"entities on a service", "SVC", set("entities", []any{}), "entities: is not allowed here"},
		{"entity field without type", "DM", set("entities", []any{map[string]any{"name": "A", "fields": []any{map[string]any{"name": "x"}}}}), "entities[0].fields[0].type: is required"},
		{"outside requires", "OUT", set("requires", []any{}), "requires: is not allowed here (kind is outside)"},
		{"outside class", "OUT", set("class", "burn"), "class: is not allowed here"},
		{"product parent", "PROD", set("parent", "SYS-01a27f54-e1b5-7702-8000-000000000002"), "parent: is not allowed here (kind is product)"},
		{"product exposes", "PROD", set("exposes", []any{}), "exposes: is not allowed here"},
		{"node status", "SVC", set("status", "accepted"), "status: must be one of \"active\", \"parked\""},
		{"decision without about", "ADR-01a27f54-e1b5-7708", set("about", []any{}), "about: needs at least 1 item"},
		{"decision without status", "ADR-01a27f54-e1b5-7708", drop("status"), "status: is required"},
		{"decision status", "ADR-01a27f54-e1b5-7708", set("status", "open"), "status: must be one of \"accepted\", \"superseded\""},
		{"decision with options", "ADR-01a27f54-e1b5-7708", set("options", []any{"a"}), "options: is not allowed here"},
		{"proposal without about", "PROP", drop("about"), "about: is required (kind is proposal)"},
		{"proposal with empty about", "PROP", set("about", []any{}), "about: needs at least 1 item"},
		{"question without about", "Q", drop("about"), "about: is required (kind is question)"},
		{"question with empty about", "Q", set("about", []any{}), "about: needs at least 1 item"},
		{"name with a trailing space", "SVC", set("name", "store "), "name: "},
		{"name with a leading space", "SVC", set("name", " store"), "name: "},
		{"name with a newline", "SVC", set("name", "a\nb"), "name: "},
		{"name with a tab", "SVC", set("name", "a\tb"), "name: "},
		{"proposal status", "PROP", set("status", "answered"), "status: must be one of \"open\", \"accepted\", \"rejected\""},
		{"proposal supersedes", "PROP", set("supersedes", "ADR-01a27f54-e1b5-7708-8000-000000000008"), "supersedes: is not allowed here"},
		{"cite without ref", "PROP", set("cites", []any{map[string]any{"superseded": true}}), "cites[0].ref: is required"},
		{"question without undo", "Q", drop("undo"), "undo: is required"},
		{"question undo", "Q", set("undo", "never"), "undo: must be one of"},
		{"question without options", "Q", set("options", []any{}), "options: needs at least 1 item"},
		{"question status", "Q", set("status", "accepted"), "status: must be one of \"open\", \"answered\""},
		{"question supersedes", "Q", set("supersededBy", "ADR-01a27f54-e1b5-7708-8000-000000000008"), "supersededBy: is not allowed here"},
		{"file without a type", "SVC", set("files", []any{map[string]any{"path": "a.md"}}), "files[0].type: is required"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := valid(t, c.prefix)
			c.edit(m)
			problems := readOne(t, m)
			for _, p := range problems {
				if strings.HasPrefix(p.Msg, c.want) && filepath.Base(p.Loc.File) == "node.json" {
					return
				}
			}
			t.Errorf("want a problem starting %q, got:\n%s", c.want, messages(problems))
		})
	}
}

// A record's parent is an ID like any node's, and the message says so in full.
func TestManifestRecordParentNotAnID(t *testing.T) {
	m := valid(t, "ADR-01a27f54-e1b5-7708")
	m["parent"] = "catalog"
	var got []string
	for _, p := range readOne(t, m) {
		got = append(got, p.Msg)
	}
	want := `parent: "catalog" does not match "^[A-Z]+-[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$": a prefix, a hyphen and a lowercase version 7 UUID`
	if len(got) != 1 || got[0] != want {
		t.Errorf("problems:\n%q\nwant exactly:\n%q", got, want)
	}
}

func TestManifestRecordTemplate(t *testing.T) {
	old := valid(t, "ADR-01a27f54-e1b5-7709")
	delete(old, "supersededBy")
	if got := readOne(t, old); !strings.Contains(messages(got), "supersededBy: is required (status is superseded)") {
		t.Errorf("a superseded decision without supersededBy:\n%s", messages(got))
	}
	live := valid(t, "ADR-01a27f54-e1b5-7708")
	live["supersededBy"] = "ADR-01a27f54-e1b5-7709-8000-000000000009"
	if got := readOne(t, live); !strings.Contains(messages(got), "supersededBy: is not allowed here (status is accepted)") {
		t.Errorf("an accepted decision with supersededBy:\n%s", messages(got))
	}
}

func TestManifestSyntaxErrorHasPlace(t *testing.T) {
	dir := t.TempDir()
	id := "SVC-01a27f54-e1b5-7703-8000-000000000003"
	testutil.Write(t, dir, map[string]string{id + "/node.json": "{\n  \"forma\": \"node\",\n  \"version\": 1,,\n}\n"})
	_, problems, err := ReadNodeFolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || problems[0].Code != "syntax" || problems[0].Loc.Line != 3 {
		t.Errorf("want one syntax problem on line 3, got:\n%s", messages(problems))
	}
}

func TestManifestNotAnObject(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"SVC-x/node.json": "[1]\n"})
	_, problems, _ := ReadNodeFolders(dir)
	if !strings.Contains(messages(problems), "must be an object, not an array") {
		t.Errorf("problems:\n%s", messages(problems))
	}
}

func TestManifestFolderNamedByID(t *testing.T) {
	m := valid(t, "SVC")
	b, _ := json.Marshal(m)
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"store/node.json": string(b)})
	ms, problems, _ := ReadNodeFolders(dir)
	if len(problems) != 1 || !strings.HasPrefix(problems[0].Msg, "id: the folder is named \"store\"") {
		t.Errorf("problems:\n%s", messages(problems))
	}
	if len(ms) != 0 {
		t.Errorf("a manifest in a folder that is not its ID was returned: %d manifests", len(ms))
	}
}

func TestManifestNameWithInnerSpaceIsAllowed(t *testing.T) {
	m := valid(t, "SVC")
	m["name"] = "object store"
	if got := readOne(t, m); len(got) > 0 {
		t.Errorf("problems:\n%s", messages(got))
	}
}

func TestManifestRepeatedKeyIsRefused(t *testing.T) {
	id := "SVC-01a27f54-e1b5-7703-8000-000000000003"
	body := "{\n  \"forma\": \"node\",\n  \"version\": 1,\n  \"id\": \"" + id + "\",\n  \"kind\": \"service\",\n  \"name\": \"a\",\n  \"files\": [],\n  \"name\": \"b\"\n}\n"
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{id + "/node.json": body})
	ms, problems, err := ReadNodeFolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 0 || len(problems) != 1 || problems[0].Code != "duplicate-key" || problems[0].Loc.Line != 8 || !strings.Contains(problems[0].Msg, `"name"`) {
		t.Errorf("want one duplicate-key problem on line 8, got:\n%s", messages(problems))
	}
	// The same key in two different objects is not a repeat.
	same := `{"a":{"x":1},"b":{"x":2},"c":[{"x":1},{"x":2}]}`
	if err := checkDuplicateKeys([]byte(same)); err != nil {
		t.Errorf("keys of separate objects: %v", err)
	}
	if err := checkDuplicateKeys([]byte(`{"a":{"x":1,"x":2}}`)); err == nil {
		t.Error("a repeated key in a nested object passed")
	}
}

func TestManifestLintSymbolicLink(t *testing.T) {
	id := "SVC-01a27f54-e1b5-7703-8000-000000000003"
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, outside, map[string]string{"secret.md": "x\n"})
	m := valid(t, "SVC")
	m["files"] = []any{map[string]any{"path": "link.md", "type": "prose"}, map[string]any{"path": "dir/secret.md", "type": "prose"}}
	b, _ := json.Marshal(m)
	testutil.Write(t, dir, map[string]string{id + "/node.json": string(b)})
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(dir, id, "link.md")); err != nil {
		t.Skip("symbolic links are not available:", err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, id, "dir")); err != nil {
		t.Skip("symbolic links are not available:", err)
	}
	_, problems, err := ReadNodeFolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range problems {
		if p.Code == "file-outside" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("want 2 file-outside problems (a linked file and a linked folder), got:\n%s", messages(problems))
	}
}

func TestManifestDotNamesAreIgnored(t *testing.T) {
	id := "SVC-01a27f54-e1b5-7703-8000-000000000003"
	m := valid(t, "SVC")
	b, _ := json.Marshal(m)
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		id + "/node.json":         string(b),
		id + "/.DS_Store":         "junk\n",
		id + "/.cache/x.bin":      "junk\n",
		".DS_Store":               "junk\n",
		".trash/node.json":        "not json\n",
		".trash/" + id + "/a.txt": "junk\n",
	})
	ms, problems, err := ReadNodeFolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 || len(ms) != 1 {
		t.Errorf("want one node and no problems, got %d nodes:\n%s", len(ms), messages(problems))
	}
}

func TestManifestDotNameStillCountsWhenListed(t *testing.T) {
	m := valid(t, "SVC")
	m["files"] = []any{map[string]any{"path": ".notes.md", "type": "prose"}}
	if ps := readOne(t, m); !has(ps, "missing-file") {
		t.Errorf("a listed file that is missing is reported, whatever its name:\n%s", messages(ps))
	}
}

func TestManifestProductMayNotBeParked(t *testing.T) {
	m := valid(t, "PROD")
	m["status"] = "parked"
	ps := readOne(t, m)
	if len(ps) != 1 || ps[0].Code != "parked-product" || !strings.HasPrefix(ps[0].Msg, "status: ") || !strings.Contains(ps[0].Msg, "parked") {
		t.Errorf("want one problem on status, got:\n%s", messages(ps))
	}
	m["status"] = "active"
	if ps := readOne(t, m); len(ps) > 0 {
		t.Errorf("an active product is fine:\n%s", messages(ps))
	}
}

func TestManifestFolderWithoutManifest(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"SVC-x/notes.md": "x\n", "placement.json": "{}\n"})
	ms, problems, _ := ReadNodeFolders(dir)
	if len(ms) != 0 || len(problems) != 1 || !strings.Contains(problems[0].Msg, "has no node.json") {
		t.Errorf("problems:\n%s", messages(problems))
	}
}

// lint returns the codes of the problems of the graph in a testdata folder.
func lintCodes(t *testing.T, name string) ([]string, []diag.Problem) {
	t.Helper()
	_, problems := readGraph(t, name)
	return codes(problems, diag.Error), problems
}

func TestManifestLintUnlistedFile(t *testing.T) {
	got, problems := lintCodes(t, "unlisted-file")
	if len(got) != 1 || got[0] != "unlisted-file" {
		t.Fatalf("codes %v:\n%s", got, messages(problems))
	}
	if filepath.Base(problems[0].Loc.File) != "stray.txt" || !strings.Contains(problems[0].Msg, `"stray.txt"`) {
		t.Errorf("the problem does not name the file: %s", problems[0])
	}
}

func TestManifestLintMissingFile(t *testing.T) {
	got, problems := lintCodes(t, "missing-file")
	if len(got) != 1 || got[0] != "missing-file" {
		t.Fatalf("codes %v:\n%s", got, messages(problems))
	}
	if filepath.Base(problems[0].Loc.File) != "node.json" || !strings.HasPrefix(problems[0].Msg, "files[1].path: ") || !strings.Contains(problems[0].Msg, "gone.md") {
		t.Errorf("the problem does not name the listed file: %s", problems[0])
	}
}

func TestManifestLintUnknownFileType(t *testing.T) {
	got, problems := lintCodes(t, "unknown-type")
	if len(got) != 1 || got[0] != "unknown-file-type" {
		t.Fatalf("codes %v:\n%s", got, messages(problems))
	}
	if !strings.HasPrefix(problems[0].Msg, "files[0].type: ") || !strings.Contains(problems[0].Msg, `"essay"`) {
		t.Errorf("the problem does not name the field and the type: %s", problems[0])
	}
}

func TestManifestLintFilePaths(t *testing.T) {
	cases := []struct {
		name  string
		files string
		extra map[string]string
		want  string // a code, or "" for none
	}{
		{"outside the folder", `[{"path":"../x.md","type":"prose"}]`, nil, "file-outside"},
		{"absolute", `[{"path":"/etc/hosts","type":"prose"}]`, nil, "file-outside"},
		{"the manifest", `[{"path":"node.json","type":"prose"}]`, nil, "file-outside"},
		{"twice", `[{"path":"a.md","type":"prose"},{"path":"./a.md","type":"prose"}]`, map[string]string{"a.md": "a\n"}, "duplicate-file"},
		{"a folder", `[{"path":"sub","type":"prose"}]`, map[string]string{"sub/a.md": "a\n"}, "missing-file"},
		{"in a subfolder", `[{"path":"sub/a.md","type":"prose"}]`, map[string]string{"sub/a.md": "a\n"}, ""},
		{"unlisted in a subfolder", `[{"path":"a.md","type":"prose"}]`, map[string]string{"a.md": "a\n", "sub/b.md": "b\n"}, "unlisted-file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			id := "PROD-01a27f54-e1b5-7701-8000-000000000001"
			files := map[string]string{id + "/node.json": `{"forma":"node","version":1,"id":"` + id + `","kind":"product","name":"p","files":` + c.files + "}\n"}
			for name, body := range c.extra {
				files[id+"/"+name] = body
			}
			testutil.Write(t, dir, files)
			_, problems, err := ReadNodeFolders(dir)
			if err != nil {
				t.Fatal(err)
			}
			if c.want == "" {
				if len(problems) > 0 {
					t.Errorf("problems:\n%s", messages(problems))
				}
				return
			}
			if !has(problems, c.want) {
				t.Errorf("want %s, got:\n%s", c.want, messages(problems))
			}
		})
	}
}

func TestManifestSchemaKindsMatchTheProgram(t *testing.T) {
	var sch struct {
		Properties struct {
			Kind struct {
				Enum []string `json:"enum"`
			} `json:"kind"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schema.Node, &sch); err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, k := range sch.Properties.Kind.Enum {
		have[k] = true
	}
	for _, k := range Kinds() {
		if !have[k] {
			t.Errorf("the node schema has no kind %q", k)
		}
		prefix, _ := Prefix(k)
		if !strings.Contains(string(schema.Node), `"^`+prefix+`-"`) {
			t.Errorf("the node schema does not tie kind %q to the prefix %s", k, prefix)
		}
	}
	if len(have) != len(Kinds()) {
		t.Errorf("the node schema's kinds are the program's kinds: %v", sch.Properties.Kind.Enum)
	}
}

func TestManifestSchemaFileTypesAreTheClosedList(t *testing.T) {
	for _, c := range []struct {
		src  []byte
		want []string
	}{{schema.Node, FileTypes}, {schema.Pattern, FileTypes[:len(FileTypes)-2]}} {
		var sch struct {
			Defs struct {
				File struct {
					Properties struct {
						Type struct {
							Enum []string `json:"enum"`
						} `json:"type"`
					} `json:"properties"`
				} `json:"file"`
			} `json:"$defs"`
		}
		if err := json.Unmarshal(c.src, &sch); err != nil {
			t.Fatal(err)
		}
		if strings.Join(sch.Defs.File.Properties.Type.Enum, " ") != strings.Join(c.want, " ") {
			t.Errorf("file types in the schema %v, in the program %v", sch.Defs.File.Properties.Type.Enum, c.want)
		}
	}
}

func TestManifestSchemasCompile(t *testing.T) {
	for name, src := range map[string][]byte{"node": schema.Node, "pattern": schema.Pattern} {
		if _, err := compileSchema(src); err != nil {
			t.Errorf("%s schema: %v", name, err)
		}
	}
}

func TestManifestSchemaKeywordOutsideTheSubsetIsRefused(t *testing.T) {
	_, err := compileSchema([]byte(`{"type":"object","oneOf":[{}]}`))
	if err == nil || !strings.Contains(err.Error(), `"oneOf"`) {
		t.Errorf("err = %v", err)
	}
}

const patternJSON = `{"forma":"pattern","version":1,"name":"retry-client","patternVersion":"1","kind":"library",
 "skeleton":"A client with a retry loop.","rules":["Retries are bounded."],"class":"budget","flagged":false,
 "purpose":"purpose.md","good":"examples/good.go","bad":"examples/bad.go",
 "files":[{"path":"purpose.md","type":"prose"},{"path":"examples/good.go","type":"example"},{"path":"examples/bad.go","type":"example"}]}`

func patternDir(t *testing.T, manifest string) string {
	t.Helper()
	root := t.TempDir()
	testutil.Write(t, root, map[string]string{
		"retry-client/pattern.json": manifest, "retry-client/purpose.md": "p\n",
		"retry-client/examples/good.go": "package x\n", "retry-client/examples/bad.go": "package x\n",
	})
	return filepath.Join(root, "retry-client")
}

func TestPatternFolderValid(t *testing.T) {
	m, problems, err := ReadPatternFolder(patternDir(t, patternJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 || m == nil || m.Name != "retry-client" || m.PatternVersion != "1" || m.Good != "examples/good.go" {
		t.Errorf("m = %+v\n%s", m, messages(problems))
	}
}

// A pattern folder ignores every name that starts with a dot, as a node
// folder does.
func TestPatternFolderDotNamesAreIgnored(t *testing.T) {
	dir := patternDir(t, patternJSON)
	testutil.Write(t, dir, map[string]string{".DS_Store": "junk\n", ".cache/x.bin": "junk\n", "examples/.keep": "\n"})
	m, problems, err := ReadPatternFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 || m == nil {
		t.Errorf("a dot name fails a pattern folder:\n%s", messages(problems))
	}
}

func TestPatternFolderRejections(t *testing.T) {
	cases := []struct{ name, from, to, want string }{
		{"no rules", `"rules":["Retries are bounded."]`, `"rules":[]`, "rules: needs at least 1 item"},
		{"kind of a record", `"kind":"library"`, `"kind":"decision"`, "kind: must be one of"},
		{"unknown key", `"flagged":false`, `"flagged":false,"extra":1`, "extra: is not a key of this manifest"},
		{"good not listed", `"good":"examples/good.go"`, `"good":"examples/other.go"`, `good: "examples/other.go" is not in files`},
		{"bad listed as prose", `{"path":"examples/bad.go","type":"example"}`, `{"path":"examples/bad.go","type":"prose"}`, `bad: "examples/bad.go" is listed as "prose"`},
		{"folder is not the name", `"name":"retry-client"`, `"name":"other"`, "name: the folder is"},
		{"unlisted example", `,{"path":"examples/bad.go","type":"example"}`, ``, "examples/bad.go"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(patternJSON, c.from) {
				t.Fatalf("fixture lacks %q", c.from)
			}
			_, problems, err := ReadPatternFolder(patternDir(t, strings.Replace(patternJSON, c.from, c.to, 1)))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(messages(problems), c.want) {
				t.Errorf("want %q, got:\n%s", c.want, messages(problems))
			}
		})
	}
}
