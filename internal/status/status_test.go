package status_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/cli"
	"github.com/locusipse/forma/internal/status"
	"github.com/locusipse/forma/internal/testutil"
)

func kinds(r *status.Report) string {
	var out []string
	for _, it := range r.Items {
		s := it.Kind + " " + it.Target
		if it.Unit != "" {
			s += " " + it.Unit
		}
		if it.Slot != "" {
			s += " " + it.Slot
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func run(t *testing.T, args ...string) {
	t.Helper()
	var out, errw strings.Builder
	if code := cli.Run(args, &out, &errw); code != cli.ExitOK {
		t.Fatalf("forma %v: exit %d\n%s%s", args, code, out.String(), errw.String())
	}
}

func TestStatus(t *testing.T) {
	dir := testutil.Copy(t, testutil.Example)
	os.Remove(filepath.Join(dir, "targets", "web.kdl"))
	check := func() *status.Report {
		s := testutil.System(t, dir)
		r, err := status.Check(dir, s.Map, s.Targets)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if got := kinds(check()); got != "partition-missing terminal-c" {
		t.Errorf("before partition: %s", got)
	}
	run(t, "partition", dir)
	run(t, "project", dir, "--shape", "spec-kit")
	r := check()
	if r.OutOfDate() {
		t.Errorf("only waiting on a model, but out of date:\n%s", kinds(r))
	}
	if !strings.Contains(kinds(r), "cases-missing terminal-c place-mark") || !strings.Contains(kinds(r), "prose-pending terminal-c place-mark summary") {
		t.Errorf("after project:\n%s", kinds(r))
	}
	// a rule's wording changes: the partition and the unit are stale
	f := filepath.Join(dir, "intent", "features.kdl")
	b, _ := os.ReadFile(f)
	os.WriteFile(f, []byte(strings.Replace(string(b), "the turn does not pass", "the turn stays", 1)), 0o644)
	r = check()
	got := kinds(r)
	for _, want := range []string{"partition-stale terminal-c", "unit-stale terminal-c place-mark"} {
		if !strings.Contains(got, want) {
			t.Errorf("after an edit, no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "unit-stale terminal-c board") {
		t.Errorf("an untouched unit is stale:\n%s", got)
	}
	if r.Units["terminal-c"]["place-mark"] != "stale" || r.Units["terminal-c"]["board"] != "current" {
		t.Errorf("units: %v", r.Units)
	}
	// a generated file edited by hand
	os.WriteFile(f, b, 0o644)
	spec := filepath.Join(dir, "specs", "terminal-c", "spec-kit", "board", "spec.md")
	os.WriteFile(spec, []byte("edited\n"), 0o644)
	if got := kinds(check()); !strings.Contains(got, "file-edited terminal-c") {
		t.Errorf("a hand edit is not reported:\n%s", got)
	}
}
