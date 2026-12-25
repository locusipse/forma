package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
)

// A provider is a project with a system whose manifest a test rewrites.
type provider struct {
	t           *testing.T
	h           Home
	p           Project
	node, child string // the manifests
	nodeID      string
}

func newProvider(t *testing.T) provider {
	t.Helper()
	h := setup(t)
	p := create(t, h, newRepo(t, "engine", ""), "shop", "")
	graph := filepath.Join(p.Dir, GraphDir)
	entries, err := os.ReadDir(graph)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	nodeID, _ := arch.Mint("system")
	childID, _ := arch.Mint("library")
	out := provider{t: t, h: h, p: p, nodeID: nodeID,
		node:  filepath.Join(graph, nodeID, arch.NodeManifestFile),
		child: filepath.Join(graph, childID, arch.NodeManifestFile)}
	for _, f := range []string{out.node, out.child} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out.expose("")
	// A part of a library is not seen from outside.
	partID, _ := arch.Mint("library")
	part := filepath.Join(graph, partID, arch.NodeManifestFile)
	if err := os.MkdirAll(filepath.Dir(part), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, out.child, `{"forma":"node","version":1,"id":"`+childID+`","kind":"library","name":"core","parent":"`+nodeID+`","files":[],"exposes":[{"names":["inner"]}]}`)
	write(t, part, `{"forma":"node","version":1,"id":"`+partID+`","kind":"library","name":"part","parent":"`+childID+`","files":[],"exposes":[{"names":["hidden"]}]}`)
	return out
}

// expose rewrites the system's exposes to the entries.
func (p provider) expose(entries string) {
	p.t.Helper()
	product := filepath.Base(filepath.Dir(p.glob("PROD-*")))
	write(p.t, p.node, `{"forma":"node","version":1,"id":"`+p.nodeID+`","kind":"system","name":"api","parent":"`+product+`","files":[],"exposes":[`+entries+`]}`)
}

func (p provider) glob(pattern string) string {
	found, err := filepath.Glob(filepath.Join(p.p.Dir, GraphDir, pattern, arch.NodeManifestFile))
	if err != nil || len(found) != 1 {
		p.t.Fatal(found, err)
	}
	return found[0]
}

func (p provider) commit() string {
	p.t.Helper()
	run(p.t, p.p.Dir, "add", "-A")
	run(p.t, p.p.Dir, "commit", "--quiet", "-m", "a change")
	return strings.TrimSpace(run(p.t, p.p.Dir, "rev-parse", "HEAD"))
}

func (p provider) report() VersionReport {
	p.t.Helper()
	r, err := p.h.VersionReport("shop")
	if err != nil {
		p.t.Fatal(err)
	}
	return r
}

func (p provider) set(number string) {
	p.t.Helper()
	if _, err := p.h.SetVersion("shop", number); err != nil {
		p.t.Fatal(err)
	}
}

func what(r VersionReport) string {
	var out []string
	for _, c := range r.Changes {
		out = append(out, c.What+" "+c.Item.String())
	}
	return strings.Join(out, "; ")
}

func TestReadExposed(t *testing.T) {
	p := newProvider(t)
	id := arch.MintExposureID()
	p.expose(`{"id":"` + id + `","names":["run"],"promise":"p"}`)
	first := p.commit()
	p.expose(`{"id":"` + id + `","names":["run"],"promise":"not committed"}`)

	if _, err := p.h.Provider(arch.MintProjectID()); !errors.Is(err, ErrUnknownProject) {
		t.Error(err)
	}
	from, err := p.h.Provider(p.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dirty, err := from.Uncommitted(); err != nil || !dirty {
		t.Error(dirty, err)
	}
	head, err := from.Head()
	if err != nil || head != first {
		t.Fatal(head, err)
	}
	s, err := from.At(head)
	if err != nil {
		t.Fatal(err)
	}
	item, ok := s.Item(id)
	if !ok || item.Promise != "p" || s.Version != "0.1.0" || len(s.Items) != 2 {
		t.Error(s)
	}
	if found, err := s.Find("run"); err != nil || found.ID != id {
		t.Error(found, err)
	}
	if found, err := s.Find("inner"); err != nil || found.ID != "" {
		t.Error(found, err)
	}
	if _, err := s.Find("hidden"); err == nil {
		t.Error("an item of a part of a library is seen from outside")
	}
	if _, err := from.At(strings.Repeat("0", 40)); !errors.Is(err, ErrNoCommit) {
		t.Error(err)
	}

	// The versions after a commit, and the item at each.
	second := p.commit()
	p.set("0.2.0")
	p.expose(`{"id":"` + id + `","names":["start"],"promise":"not committed"}`)
	p.commit()
	p.set("0.3.0")
	versions, err := from.VersionsSince(first)
	if err != nil || len(versions) != 2 || versions[0].Version != "0.2.0" || versions[1].Version != "0.3.0" {
		t.Fatal(versions, err)
	}
	was := item
	for i, changed := range []bool{true, true} {
		s, err := from.At(versions[i].Commit)
		if err != nil {
			t.Fatal(err)
		}
		now, ok := s.Item(id)
		if !ok || was.Same(now) == changed || s.Version != versions[i].Version {
			t.Error(i, now)
		}
		was = now
	}
	if at, err := from.At(second); err != nil || at.Version != "0.1.0" {
		t.Error(at, err)
	}

	// A committed node that cannot be read is an error, not a removed item.
	write(t, p.node, "{")
	if _, err := from.At(p.commit()); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Error(err)
	}
}

// A manifest without a version has none, and setting one is one commit of the
// manifest alone.
func TestSetFirstVersion(t *testing.T) {
	p := newProvider(t)
	file := filepath.Join(p.p.Dir, ManifestFile)
	write(t, file, strings.Replace(read(t, file), "  \"project_version\": \"0.1.0\",\n", "", 1))
	if _, err := p.h.SetVersion("shop", "3.0.0"); err == nil {
		t.Error("a manifest with a change that is not committed was rewritten")
	}
	p.commit()
	if r := p.report(); r.Current != "" || r.Proposed != "0.1.0" {
		t.Error(r)
	}
	write(t, p.node, read(t, p.node)+"\n")
	p.set("3.0.0")
	if got := run(t, p.p.Dir, "show", "--name-only", "--format=%s", "HEAD"); got != "Set version 3.0.0\n\nproject.json\n" {
		t.Errorf("%q", got)
	}
	if got, err := p.h.Get("shop"); err != nil || got.Version != "3.0.0" {
		t.Error(got.Version, err)
	}
}

func TestVersion(t *testing.T) {
	p := newProvider(t)
	id := arch.MintExposureID()
	p.expose(`{"names":["run"],"promise":"p"}`)
	p.commit()
	if r := p.report(); r.Current != "0.1.0" || r.Proposed != "0.1.1" || what(r) != "added run; added inner" {
		t.Error(r.Current, r.Proposed, what(r))
	}
	p.set("0.2.0")
	if r := p.report(); r.Proposed != "" || len(r.Changes) != 0 {
		t.Error(r.Proposed, what(r))
	}
	// An item that is only given an ID has not changed, though the graph has.
	p.expose(`{"id":"` + id + `","names":["run"],"promise":"p"}`)
	p.commit()
	if r := p.report(); r.Proposed != "0.2.1" || len(r.Changes) != 0 {
		t.Error(r.Proposed, what(r))
	}
	p.expose(`{"id":"` + id + `","names":["run"],"promise":"q"}`)
	if r := p.report(); !r.Uncommitted || r.Proposed != "0.2.1" {
		t.Error("working files were counted", r.Proposed, what(r))
	}
	p.commit()
	if r := p.report(); r.Proposed != "0.3.0" || what(r) != "changed run" {
		t.Error(r.Proposed, what(r))
	}
	p.set("1.0.0")
	p.expose(`{"id":"` + id + `","names":["run"],"promise":"q"},{"names":["stop"]}`)
	p.commit()
	if r := p.report(); r.Proposed != "1.1.0" || what(r) != "added stop" {
		t.Error(r.Proposed, what(r))
	}
	p.expose(`{"names":["stop"]}`)
	p.commit()
	if r := p.report(); r.Proposed != "2.0.0" || what(r) != "added stop; removed run" {
		t.Error(r.Proposed, what(r))
	}
	for _, number := range []string{"1.0.0", "0.9.0", "1.0", "01.0.0", "v2.0.0"} {
		if _, err := p.h.SetVersion("shop", number); err == nil {
			t.Error("set", number)
		}
	}
}

// Versions are ordered by their numbers, not by their text.
func TestVersionOrderIsNumeric(t *testing.T) {
	p := newProvider(t)
	p.set("0.9.0")
	p.set("0.10.0")
	for _, number := range []string{"0.9.5", "0.10.0"} {
		if _, err := p.h.SetVersion("shop", number); err == nil {
			t.Error("set", number)
		}
	}
	p.set("9.0.0")
	p.set("10.0.0")
	p.commit()
	p.expose(`{"names":["run"]}`)
	p.commit()
	if r := p.report(); r.Proposed != "10.1.0" {
		t.Error(r.Proposed)
	}
}

// What is and is not a change of an item.
func TestItemSame(t *testing.T) {
	p := newProvider(t)
	id := arch.MintExposureID()
	modelID, _ := arch.Mint("data-model")
	file := filepath.Join(p.p.Dir, GraphDir, modelID, arch.NodeManifestFile)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	const names, fails, takes, gives = `["Loan","Copy"]`, `["late","lost"]`, `["a"]`, `"b"`
	const budget, field = `{"measure":"time","under":"1 s"}`, `"string"`
	item := func(names, fails, takes, gives, budget, field string) Item {
		t.Helper()
		write(t, file, `{"forma":"node","version":1,"id":"`+modelID+`","kind":"data-model","name":"loans","parent":"`+p.nodeID+`","files":[],`+
			`"entities":[{"name":"Loan","fields":[{"name":"x","type":`+field+`}]},{"name":"Copy"}],`+
			`"exposes":[{"id":"`+id+`","names":`+names+`,"promise":"p","fails":`+fails+`,"takes":`+takes+`,"gives":`+gives+`,"budget":`+budget+`}]}`)
		from, err := p.h.Provider(p.p.ID)
		if err != nil {
			t.Fatal(err)
		}
		s, err := from.At(p.commit())
		if err != nil {
			t.Fatal(err)
		}
		got, ok := s.Item(id)
		if !ok {
			t.Fatal(s)
		}
		return got
	}
	was := item(names, fails, takes, gives, budget, field)
	for what, c := range map[string]struct {
		now  Item
		same bool
	}{
		"names reordered": {item(`["Copy","Loan"]`, fails, takes, gives, budget, field), true},
		"fails reordered": {item(names, `["lost","late"]`, takes, gives, budget, field), true},
		"entity":          {item(names, fails, takes, gives, budget, `"int"`), false},
		"fails":           {item(names, `["late"]`, takes, gives, budget, field), false},
		"takes":           {item(names, fails, `["c"]`, gives, budget, field), false},
		"gives":           {item(names, fails, takes, `"c"`, budget, field), false},
		"budget":          {item(names, fails, takes, gives, `{"measure":"time","under":"2 s"}`, field), false},
	} {
		if was.Same(c.now) != c.same {
			t.Errorf("%s: same is %v", what, !c.same)
		}
	}
}
