package projection_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/projection"
	"github.com/locusipse/forma/internal/shape"
)

func setup(t *testing.T, shapeName string) projection.Inputs {
	t.Helper()
	p, err := project.Find(project.Args{Dir: "../../examples/intent-maps/tic-tac-toe"})
	if err != nil {
		t.Fatal(err)
	}
	problems, err := p.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range problems {
		if pr.Severity == intent.Error {
			t.Fatalf("%v", problems)
		}
	}
	s := p.Systems[0]
	tc := s.Target("terminal-c")
	part, err := partition.Build(s.Map, tc)
	if err != nil {
		t.Fatal(err)
	}
	fsys, _ := forma.Shape(shapeName)
	sh, problems, err := shape.Load(fsys, shapeName)
	if err != nil || len(problems) > 0 {
		t.Fatalf("%v %v", err, problems)
	}
	return projection.Inputs{Map: s.Map, Target: tc, Partition: part, Shape: sh, Out: t.TempDir()}
}

var slotMarker = regexp.MustCompile(`<!-- forma:slot ([a-z-]+) -->`)

func slotsIn(t *testing.T, dir string, files ...string) map[string]bool {
	t.Helper()
	found := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range slotMarker.FindAllStringSubmatch(string(b), -1) {
			found[m[1]] = true
		}
	}
	return found
}

// TestSpecKit is acceptance check C4: one spec per unit in the Spec Kit
// shape, each carrying the five required slots.
func TestSpecKit(t *testing.T) {
	in := setup(t, "spec-kit")
	res, err := projection.Project(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Partition.Units) != 6 {
		t.Fatalf("units: %d", len(in.Partition.Units))
	}
	for _, u := range in.Partition.Units {
		dir := filepath.Join(in.Out, projection.UnitDir(u.Name))
		found := slotsIn(t, dir, "spec.md", "plan.md", "tasks.md")
		for _, r := range shape.Required {
			if !found[r] {
				t.Errorf("unit %s lacks slot %s", u.Name, r)
			}
		}
	}
	if len(res.Files) != 6*3+1 {
		t.Errorf("files: %v", res.Files)
	}
	spec, _ := os.ReadFile(filepath.Join(in.Out, "place-mark", "spec.md"))
	for _, want := range []string{"**place-mark.2** (must)", "**rules.inv3**", "`board.put`: takes mark, cell", "`src/rules/`"} {
		if !bytes.Contains(spec, []byte(want)) {
			t.Errorf("place-mark/spec.md lacks %q", want)
		}
	}
	if len(res.Pending) != 18 {
		t.Errorf("pending prose: %d, want 3 slots for each of 6 units", len(res.Pending))
	}
}

// TestProseCache checks that prose the spec writer wrote for the current
// inputs is used, and that projecting again changes no byte.
func TestProseCache(t *testing.T) {
	in := setup(t, "spec-kit")
	res, err := projection.Project(in)
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := os.ReadFile(filepath.Join(in.Out, ".forma", "prompts", "place-mark.md"))
	if err != nil || !bytes.Contains(prompt, []byte("## Write: summary")) {
		t.Fatalf("prompt bundle: %v\n%s", err, prompt)
	}
	for _, p := range res.Pending {
		body := fmt.Sprintf("<!-- forma:prose inputs=%s -->\nProse for %s of %s.\n", p.Inputs, p.Slot, p.Unit)
		path := filepath.Join(in.Out, p.File)
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(body), 0o644)
	}
	res2, err := projection.Project(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Pending) != 0 {
		t.Errorf("prose still pending: %v", res2.Pending)
	}
	spec, _ := os.ReadFile(filepath.Join(in.Out, "place-mark", "spec.md"))
	if !bytes.Contains(spec, []byte("Prose for summary of place-mark.")) {
		t.Errorf("cached prose not used:\n%s", spec)
	}
	if _, err := os.Stat(filepath.Join(in.Out, ".forma", "prompts")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(in.Out, ".forma", "prompts"))
		if len(entries) != 0 {
			t.Errorf("prompt bundles left for finished units: %d", len(entries))
		}
	}
	before := snapshot(t, in.Out)
	if _, err := projection.Project(in); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, in.Out); after != before {
		t.Errorf("a projection with unchanged inputs changed the files")
	}
	lock, _ := os.ReadFile(filepath.Join(in.Out, "forma.lock"))
	if bytes.Contains(lock, []byte(`status="pending"`)) || !bytes.Contains(lock, []byte(`status="cached"`)) {
		t.Errorf("lock:\n%s", lock)
	}
}

func snapshot(t *testing.T, dir string) string {
	var b strings.Builder
	var paths []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	sort.Strings(paths)
	for _, p := range paths {
		data, _ := os.ReadFile(p)
		fmt.Fprintf(&b, "%s\n%s\n", p, data)
	}
	return b.String()
}

func TestOpenSpec(t *testing.T) {
	in := setup(t, "openspec")
	if _, err := projection.Project(in); err != nil {
		t.Fatal(err)
	}
	files := []string{"initial/proposal.md", "initial/design.md", "initial/tasks.md"}
	for _, u := range in.Partition.Units {
		files = append(files, "initial/specs/"+projection.UnitDir(u.Name)+"/spec.md")
	}
	found := slotsIn(t, in.Out, files...)
	for _, r := range shape.Required {
		if !found[r] {
			t.Errorf("the change lacks slot %s", r)
		}
	}
	spec, _ := os.ReadFile(filepath.Join(in.Out, "initial/specs/place-mark/spec.md"))
	if !bytes.Contains(spec, []byte("## ADDED Requirements")) || !bytes.Contains(spec, []byte("### Requirement: place-mark.3")) {
		t.Errorf("spec delta:\n%s", spec)
	}
	// the change's prose bundle carries every unit's binary parts
	bundle, err := os.ReadFile(filepath.Join(in.Out, ".forma", "prompts", "initial.md"))
	if err != nil {
		t.Fatal(err)
	}
	for i, u := range in.Partition.Units {
		if !bytes.Contains(bundle, []byte(fmt.Sprintf("## Unit %d: %s ", i+1, u.Name))) {
			t.Errorf("the change's prose bundle lacks unit %s", u.Name)
		}
	}
	if !bytes.Contains(bundle, []byte("place-mark.3")) || !bytes.Contains(bundle, []byte("rules.inv2")) {
		t.Errorf("the change's prose bundle lacks the rules and invariants")
	}
}

func TestRemovesWhatItNoLongerWrites(t *testing.T) {
	in := setup(t, "spec-kit")
	if _, err := projection.Project(in); err != nil {
		t.Fatal(err)
	}
	in.Partition.Units = in.Partition.Units[:5] // keyboard-pick parked
	if _, err := projection.Project(in); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(in.Out, "keyboard-pick", "spec.md")); !os.IsNotExist(err) {
		t.Errorf("the removed unit's spec is still there: %v", err)
	}
}
