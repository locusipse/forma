package trace_test

import (
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/testutil"
	"github.com/locusipse/forma/internal/trace"
)

func TestFollow(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	specs, src := t.TempDir(), t.TempDir()
	testutil.Write(t, specs, map[string]string{
		"terminal-c/spec-kit/place-mark/spec.md": "- **place-mark.2**: picking an occupied cell is rejected\n- place-mark.21 is another id\n",
		"terminal-c/spec-kit/forma.lock":         "place-mark.2\n",
	})
	testutil.Write(t, src, map[string]string{
		"tests/test_rules.c": "void test_place_mark_2_rejects_occupied(void) {}\nvoid test_place_mark_21(void) {}\n",
		"src/rules/rules.c":  "/* place-mark.2 is handled here, but this is not a test */\n",
		"web/rules.test.ts":  "it('rejects an occupied cell [place-mark.2]', () => {});\n",
		"web/board.spec.ts":  "it('board.inv1', () => {});\n",
	})
	parts := map[string]*partition.Partition{}
	for _, tg := range s.Targets {
		p, err := partition.Build(s.Map, tg)
		if err != nil {
			t.Fatal(err)
		}
		parts[tg.Name] = p
	}
	rules := trace.Rules(s.Map, s.Targets)
	var ids []string
	for _, r := range rules {
		ids = append(ids, r.ID)
	}
	ix, err := trace.NewIndex(specs, src, ids)
	if err != nil {
		t.Fatal(err)
	}
	var tr trace.Trace
	for _, r := range rules {
		if r.ID == "place-mark.2" {
			tr = trace.Follow(r, parts, ix)
		}
	}
	if len(tr.Specs) != 1 || tr.Specs[0].Line != 1 {
		t.Errorf("specs: %+v", tr.Specs)
	}
	if len(tr.Tests) != 2 {
		t.Errorf("tests: %+v", tr.Tests)
	}
	for _, h := range tr.Tests {
		if strings.Contains(h.File, "src/rules") || strings.Contains(h.Text, "place_mark_21") {
			t.Errorf("a hit that is not a test of place-mark.2: %+v", h)
		}
	}
	if strings.Join(tr.Units["terminal-c"], " ") != "place-mark" || strings.Join(tr.Units["web"], " ") != "place-mark" {
		t.Errorf("units: %v", tr.Units)
	}
	for _, r := range rules {
		if r.ID == "board.inv1" {
			if f := trace.Follow(r, parts, ix); len(f.Tests) != 1 || strings.Join(f.Units["terminal-c"], " ") != "board" {
				t.Errorf("an invariant: %+v", f)
			}
		}
	}
}

func TestIsTest(t *testing.T) {
	for p, want := range map[string]bool{"a/x_test.go": true, "a/x.go": false, "web/a.test.ts": true, "web/a.spec.tsx": true,
		"tests/rules.c": true, "src/test_rules.c": true, "src/rules_test.c": true, "src/contest.c": false} {
		if trace.IsTest(p) != want {
			t.Errorf("IsTest(%s) = %v", p, !want)
		}
	}
}
