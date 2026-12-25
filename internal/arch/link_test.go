package arch

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

const (
	otherProject = "PRJ-01a2a585-0d90-7689-9a19-bf85a08178b6"
	ownProject   = "PRJ-01a2a585-0d90-7689-9a19-bf85a08178b7"
	itemID       = "EXP-01a2a585-0d90-7689-9a19-bf85a08178b8"
)

// link is a link entry of a requires, with the keys of with over it; a nil
// value takes a key away.
func link(with map[string]any) map[string]any {
	l := map[string]any{"project": otherProject, "item": itemID, "follow": "latest",
		"checked": map[string]any{"version": "0.2.0", "commit": strings.Repeat("a", 40)}}
	maps.Copy(l, with)
	maps.DeleteFunc(l, func(_ string, v any) bool { return v == nil })
	return l
}

// linkGraph is a project folder whose graph has a system with the requires
// entries.
func linkGraph(t *testing.T, requires ...any) testutil.Graph {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "project.json"), []byte(`{"forma":"project","id":"`+ownProject+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := testutil.System("app")
	s.Props["requires"] = requires
	return testutil.WriteGraph(t, filepath.Join(root, "graph"), s)
}

func TestLintLink(t *testing.T) {
	for name, c := range map[string]struct {
		requires []any
		want     string // "" for a clean graph
	}{
		"a link":                   {[]any{link(nil)}, ""},
		"pinned with no version":   {[]any{link(map[string]any{"follow": "pinned", "checked": map[string]any{"commit": strings.Repeat("b", 64)}})}, ""},
		"own project":              {[]any{link(map[string]any{"project": ownProject})}, "a link reaches another project"},
		"the same item twice":      {[]any{link(nil), link(map[string]any{"follow": "pinned"})}, "twice"},
		"a node as well":           {[]any{link(map[string]any{"node": prodID})}, "requires[0].node: is not allowed here"},
		"uses":                     {[]any{link(map[string]any{"uses": []any{}})}, "requires[0].uses: is not allowed here"},
		"no item":                  {[]any{link(map[string]any{"item": nil})}, "requires[0].item: is required"},
		"no follow":                {[]any{link(map[string]any{"follow": nil})}, "requires[0].follow: is required"},
		"no checked":               {[]any{link(map[string]any{"checked": nil})}, "requires[0].checked: is required"},
		"another follow":           {[]any{link(map[string]any{"follow": "newest"})}, "requires[0].follow: must be one of"},
		"a project by name":        {[]any{link(map[string]any{"project": "shop"})}, "requires[0].project"},
		"an item by name":          {[]any{link(map[string]any{"item": "api"})}, "requires[0].item"},
		"a short commit":           {[]any{link(map[string]any{"checked": map[string]any{"commit": "abc123"}})}, "requires[0].checked.commit"},
		"a bad version":            {[]any{link(map[string]any{"checked": map[string]any{"version": "1.0", "commit": strings.Repeat("a", 40)}})}, "requires[0].checked.version"},
		"an item and no project":   {[]any{map[string]any{"node": prodID, "item": itemID}}, "requires[0].item: is not allowed here"},
		"neither node nor project": {[]any{map[string]any{}}, "requires[0].node: is required"},
	} {
		t.Run(name, func(t *testing.T) {
			_, got := load(t, linkGraph(t, c.requires...).Dir)
			if c.want == "" && got != "" || !strings.Contains(got, c.want) {
				t.Errorf("want %q, got %q", c.want, got)
			}
		})
	}
}

func TestLintItemID(t *testing.T) {
	exposure := func(id, name string) map[string]any {
		return map[string]any{"id": id, "names": []any{name}, "promise": "p"}
	}
	for name, c := range map[string]struct {
		exposes []any
		want    string
	}{
		"one":          {[]any{exposure(itemID, "a")}, ""},
		"repeated":     {[]any{exposure(itemID, "a"), exposure(itemID, "b")}, "has its own ID"},
		"wrong prefix": {[]any{exposure(otherProject, "a")}, "exposes[0].id"},
		"empty":        {[]any{exposure("", "a")}, "exposes[0].id"},
	} {
		t.Run(name, func(t *testing.T) {
			s := testutil.System("app")
			s.Props["exposes"] = c.exposes
			_, got := load(t, testutil.WriteGraph(t, t.TempDir(), s).Dir)
			if c.want == "" && got != "" || !strings.Contains(got, c.want) {
				t.Errorf("want %q, got %q", c.want, got)
			}
		})
	}
}

func TestMintItemID(t *testing.T) {
	dir := t.TempDir()
	ids := testutil.WriteGraph(t, dir, testutil.System("app"))
	file := filepath.Join(dir, ids.ID("app"), NodeManifestFile)
	const manifest = `{"forma":"node", "version": 1, "id": "%s", "kind": "system", "name": "app",
 "parent": "%s", "files": [], "intent": "i", "invariants": ["x"],
 "exposes": [ {"names": ["run"], "promise": "p"},
	{
		"names": ["stop", "halt"]
	} ]
}
`
	before := strings.Replace(strings.Replace(manifest, "%s", ids.ID("app"), 1), "%s", ids.ID("product"), 1)
	if err := os.WriteFile(file, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	g, _ := load(t, dir)
	id, minted, err := MintItemID(g.ByID(ids.ID("app")), "halt")
	if err != nil || !minted || !IsExposureID(id) {
		t.Fatal(id, minted, err)
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(before, "{\n\t\t\"names\"", "{\n\t\t\"id\": \""+id+"\",\n\t\t\"names\"", 1)
	if string(after) != want {
		t.Errorf("got\n%s\nwant\n%s", after, want)
	}
	g, problems := load(t, dir)
	if problems != "" {
		t.Error(problems)
	}
	n := g.ByID(ids.ID("app"))
	if again, minted, err := MintItemID(n, "stop"); err != nil || minted || again != id {
		t.Error("the ID changed:", again, minted, err)
	}
	if _, _, err := MintItemID(n, "gone"); err == nil || !strings.Contains(err.Error(), "run, stop, halt") {
		t.Error(err)
	}
}

func TestEditsKeepItemIDs(t *testing.T) {
	s := testutil.System("app")
	s.Props["exposes"] = []any{map[string]any{"id": itemID, "names": []any{"run"}, "promise": "p"}}
	dir := t.TempDir()
	ids := testutil.WriteGraph(t, dir, s)
	apply := func(exposes string) error {
		g, _ := load(t, dir)
		_, err := g.ApplyEdits([]Edit{{Op: OpChange, Node: ids.ID("app"), Manifest: json.RawMessage(`{"exposes":` + exposes + `}`)}},
			func(file string, data []byte) error { return os.WriteFile(file, data, 0o644) })
		return err
	}
	if err := apply(`[{"names":["start"]},{"names":["run","go"],"promise":"q"}]`); err != nil {
		t.Fatal(err)
	}
	g, problems := load(t, dir)
	ex := g.ByID(ids.ID("app")).Manifest.Exposes
	if problems != "" || ex[0].ID != "" || ex[1].ID != itemID || ex[1].Promise != "q" {
		t.Error(problems, ex)
	}
	made := strings.Replace(itemID, "b8", "b9", 1)
	if err := apply(`[{"id":"` + made + `","names":["run"]}]`); err == nil || !strings.Contains(err.Error(), "mints") {
		t.Error("an ID that was made up:", err)
	}
}

// Writing a link and its record keeps the file's layout.
func TestLinkRecords(t *testing.T) {
	link := Requirement{Project: "PRJ-x", Item: "EXP-y", Follow: FollowLatest, Checked: &Checked{Commit: "a"}}
	entry := `{"project":"PRJ-x","item":"EXP-y","follow":"latest","checked":{"commit":"a"}}`
	for _, c := range [][2]string{
		{`{"name":"n"}`, `{"name":"n","requires":[` + entry + `]}`},
		{`{"name":"n","requires":[]}`, `{"name":"n","requires":[` + entry + `]}`},
		{`{"name":"n","requires":[{"node":"A"}]}`, `{"name":"n","requires":[{"node":"A"},` + entry + `]}`},
		{"{\r\n\t\"requires\": []\r\n}\r\n", strings.ReplaceAll(`{
	"requires": [
		{
			"project": "PRJ-x",
			"item": "EXP-y",
			"follow": "latest",
			"checked": {
				"commit": "a"
			}
		}
	]
}
`, "\n", "\r\n")},
	} {
		got, err := AddLink([]byte(c[0]), link)
		if err != nil || string(got) != c[1] {
			t.Errorf("%q: %v\n%q\nwant %q", c[0], err, got, c[1])
			continue
		}
		// The version comes and goes; the record found is that of the item.
		with, err := SetChecked(got, "PRJ-x", "EXP-y", Checked{"1.0.0", "b"})
		var m, after Manifest
		if err == nil {
			err = json.Unmarshal(with, &m)
		}
		if err != nil || *m.Requires[len(m.Requires)-1].Checked != (Checked{"1.0.0", "b"}) {
			t.Errorf("%v\n%s", err, with)
		}
		without, err := SetChecked(with, "PRJ-x", "EXP-y", Checked{Commit: "c"})
		if err == nil {
			err = json.Unmarshal(without, &after)
		}
		if err != nil || *after.Requires[len(after.Requires)-1].Checked != (Checked{Commit: "c"}) {
			t.Errorf("%v\n%s", err, without)
		}
	}
	if _, err := SetChecked([]byte(`{"requires":[{"node":"A"}]}`), "PRJ-x", "EXP-y", Checked{}); err == nil {
		t.Error("a link that is not there was set")
	}
}
