package forma

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/shape"
)

var placeholder = regexp.MustCompile(`<([^<>"]+)>`)

// fill turns a template's placeholders into names: <other system> becomes
// other-system.
func fill(src string) string {
	return placeholder.ReplaceAllStringFunc(src, func(m string) string {
		return strings.ReplaceAll(strings.Trim(m, "<>"), " ", "-")
	})
}

func write(t *testing.T, dir, name, data string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestSkillTemplates loads each KDL template of the map skills, with its
// placeholders filled in, through the program's own readers: every node
// and property a template shows must be in the vocabulary.
func TestSkillTemplates(t *testing.T) {
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join("plugins/forma/skills", p))
		if err != nil {
			t.Fatal(err)
		}
		return fill(string(b))
	}
	dir := t.TempDir()
	check := func(name string, problems []intent.Problem, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, p := range problems {
			t.Errorf("%s: %s", name, p)
		}
	}
	m, problems, err := intent.LoadMap([]string{write(t, dir, "map.kdl", read("ingest/templates/map.kdl"))})
	check("ingest/templates/map.kdl", problems, err)
	if m != nil && m.Draft == nil {
		t.Errorf("the map template does not start as a draft")
	}
	_, problems, err = intent.LoadTarget(write(t, dir, "target.kdl", read("target/templates/target.kdl")))
	check("target/templates/target.kdl", problems, err)
	_, problems, err = intent.LoadAtlas(write(t, dir, "atlas.kdl", read("sort/templates/atlas.kdl")))
	check("sort/templates/atlas.kdl", problems, err)

	// the shape template, with a template file that places every slot and
	// its prose description, is a valid shape
	sdir := filepath.Join(dir, "shape")
	os.MkdirAll(sdir, 0o755)
	write(t, sdir, "shape.kdl", read("shape/templates/shape.kdl"))
	write(t, sdir, "prose.md", read("shape/templates/prose.md"))
	write(t, sdir, "file.md.tmpl", "{{.Banner}}\n{{slot \"scope\"}}\n{{slot \"interfaces\"}}\n{{slot \"rules\"}}\n{{slot \"approach\"}}\n{{slot \"checks\"}}\n")
	_, problems, err = shape.Load(os.DirFS(sdir), "name")
	check("shape/templates/shape.kdl", problems, err)
}
