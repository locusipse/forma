package shape_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/locusipse/forma"
	"github.com/locusipse/forma/internal/shape"
)

func TestShippedShapesAreValid(t *testing.T) {
	names := forma.Shapes()
	if strings.Join(names, " ") != "spec-kit openspec" {
		t.Errorf("shapes with a projection: %v", names)
	}
	for _, name := range names {
		fsys, _ := forma.Shape(name)
		s, problems, err := shape.Load(fsys, name)
		if err != nil || len(problems) > 0 {
			t.Errorf("%s: %v %v", name, err, problems)
			continue
		}
		for _, r := range shape.Required {
			if s.Slot(r) == nil {
				t.Errorf("%s lacks %s", name, r)
			}
		}
	}
}

const manifest = `shape "mini" version="1" {
    grain "unit"
    file "spec.md" template="spec.md.tmpl" {
        slot "scope" from="unit.path" fill="binary"
        slot "interfaces" from="unit.calls" fill="binary"
        slot "rules" from="unit.covers" fill="binary"
        slot "approach" from="target" fill="model"
        slot "checks" from="unit.cases" fill="binary"
    }
}
`

const tmpl = `{{slot "scope"}} {{slot "interfaces"}} {{slot "rules"}} {{slot "approach"}} {{slot "checks"}}`

func load(files map[string]string) []string {
	fsys := fstest.MapFS{}
	for k, v := range files {
		fsys[k] = &fstest.MapFile{Data: []byte(v)}
	}
	_, problems, _ := shape.Load(fsys, "mini")
	var codes []string
	for _, p := range problems {
		codes = append(codes, p.Code)
	}
	return codes
}

// TestRequiredSlots is the second half of acceptance check C4: a shape
// manifest that lacks a required slot is rejected.
func TestRequiredSlots(t *testing.T) {
	good := map[string]string{"shape.kdl": manifest, "spec.md.tmpl": tmpl, "prose.md": "## approach\n\nHow.\n"}
	if codes := load(good); len(codes) != 0 {
		t.Fatalf("a complete shape was rejected: %v", codes)
	}
	for _, slot := range shape.Required {
		bad := map[string]string{
			"shape.kdl":    strings.Replace(manifest, `slot "`+slot+`"`, `slot "other-`+slot+`"`, 1),
			"spec.md.tmpl": strings.Replace(tmpl, `slot "`+slot+`"`, `slot "other-`+slot+`"`, 1),
			"prose.md":     "## approach\n\nHow.\n## other-approach\n\nHow.\n",
		}
		if codes := load(bad); !contains(codes, "missing-slot") {
			t.Errorf("a shape without %s was not rejected: %v", slot, codes)
		}
	}
	cases := []struct{ name, from, to, code string }{
		{"rules by a model", `slot "rules" from="unit.covers" fill="binary"`, `slot "rules" fill="model"`, "slot-fill"},
		{"unknown source", `from="unit.path"`, `from="unit.colour"`, "slot-from"},
		{"unknown grain", `grain "unit"`, `grain "epic"`, "grain"},
		{"missing template", `template="spec.md.tmpl"`, `template="nope.tmpl"`, "missing-template"},
	}
	for _, c := range cases {
		files := map[string]string{"shape.kdl": strings.Replace(manifest, c.from, c.to, 1), "spec.md.tmpl": tmpl, "prose.md": "## approach\n\nx\n## rules\n\nx\n"}
		if codes := load(files); !contains(codes, c.code) {
			t.Errorf("%s: want %s, got %v", c.name, c.code, codes)
		}
	}
	files := map[string]string{"shape.kdl": manifest, "spec.md.tmpl": strings.Replace(tmpl, `{{slot "checks"}}`, "", 1), "prose.md": "## approach\n\nx\n"}
	if codes := load(files); !contains(codes, "unplaced-slot") {
		t.Errorf("a slot the template never places was not reported: %v", codes)
	}
	files = map[string]string{"shape.kdl": manifest, "spec.md.tmpl": tmpl}
	if codes := load(files); !contains(codes, "missing-prose") {
		t.Errorf("a model slot with no description was not reported: %v", codes)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
