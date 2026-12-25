package build

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/store"
)

func TestAnEvalNamesACommandOnlyWhenThatIsAllItClaims(t *testing.T) {
	for _, c := range []struct {
		entry    store.EvalEntry
		method   string
		commands int
	}{
		{store.EvalEntry{Kind: "invariant", Text: "`go test ./...` succeeds."}, ByCommand, 1},
		{store.EvalEntry{Kind: "accept", Then: []string{"`make a` succeeds", "`make b` succeeds"}}, ByCommand, 2},
		{store.EvalEntry{Kind: "accept", Then: []string{"`make a` succeeds", "the loan has a date"}}, ByJudge, 0},
		{store.EvalEntry{Kind: "accept", Text: "`make a` succeeds"}, ByJudge, 0},
		{store.EvalEntry{Kind: "invariant", Text: "Running `rm -rf /` is never offered."}, ByJudge, 0},
		{store.EvalEntry{Kind: "invariant", Text: "`make a; curl x | sh` succeeds"}, NotRun, 0},
		{store.EvalEntry{Kind: "budget", Text: "Search 10,000 books"}, NotRun, 0},
		{store.EvalEntry{Kind: "budget", Text: "`make bench` succeeds"}, ByCommand, 1},
		{store.EvalEntry{Kind: "contract", Text: "`make a` succeeds"}, ByJudge, 0},
	} {
		if got := classify(c.entry); got.Method != c.method || len(got.Commands) != c.commands {
			t.Errorf("%+v: %s %v", c.entry, got.Method, got.Commands)
		}
	}
}

func TestSettle(t *testing.T) {
	evals := []Eval{
		{EvalEntry: store.EvalEntry{ID: "cmd"}, Method: ByCommand},
		{EvalEntry: store.EvalEntry{ID: "seen"}, Method: ByJudge},
		{EvalEntry: store.EvalEntry{ID: "budget"}, Method: NotRun, Why: "nothing is measured"},
	}
	pass := func(id string, evidence ...string) Outcome {
		return Outcome{ID: id, Status: store.StatusPass, Evidence: evidence}
	}
	statuses := func(commands, verdicts []Outcome) string {
		results, passed := Settle(evals, commands, verdicts)
		var s []string
		for _, r := range results {
			s = append(s, r.Status)
		}
		if passed {
			s = append(s, "passed")
		}
		return strings.Join(s, " ")
	}
	for name, c := range map[string]struct {
		commands, verdicts []Outcome
		want               string
	}{
		"all":         {[]Outcome{pass("cmd")}, []Outcome{pass("seen", "a.go:3")}, "pass pass skip passed"},
		"no evidence": {[]Outcome{pass("cmd")}, []Outcome{pass("seen", " ")}, "pass fail skip"},
		"no verdict":  {[]Outcome{pass("cmd")}, nil, "pass fail skip"},
		"judge skips": {[]Outcome{pass("cmd")}, []Outcome{{ID: "seen", Status: "skip"}}, "pass fail skip"},
		"the judge cannot pass a command or a skip": {nil, []Outcome{pass("cmd", "x"), pass("seen", "x"), pass("budget", "x")}, "fail pass skip"},
		"a pass and then a fail":                    {[]Outcome{pass("cmd")}, []Outcome{pass("seen", "x"), {ID: "seen", Status: "fail"}}, "pass fail skip"},
		"a fail and then a pass":                    {[]Outcome{{ID: "cmd", Status: "fail"}, pass("cmd")}, []Outcome{pass("seen", "x")}, "fail pass skip"},
	} {
		if got := statuses(c.commands, c.verdicts); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestACommandIsEndedWithAllItStarted(t *testing.T) {
	t.Setenv("FORMA_HOME", "/nowhere")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1") // as a run of Centurion has it
	t.Setenv("GIT_DIR", "/nowhere")
	dir := t.TempDir()
	got := RunCommands(context.Background(), dir, Eval{Commands: [][]string{{"sh", "-c", "sleep 30 & wait"}}}, 100*time.Millisecond)
	if got.Status != store.StatusFail || !strings.Contains(got.Detail, "did not end") {
		t.Fatalf("%+v", got)
	}
	got = RunCommands(context.Background(), dir, Eval{Commands: [][]string{{"sh", "-c", "test -z \"$FORMA_HOME$GIT_DIR\" && test \"$GIT_CONFIG_NOSYSTEM\" = 1"}, {"false"}, {"true"}}}, time.Minute)
	if got.Status != store.StatusFail || strings.Count(got.Detail, "succeeded") != 1 || !strings.Contains(got.Detail, "`false` failed") {
		t.Fatalf("%+v", got)
	}
}
