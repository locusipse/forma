package build

import (
	"testing"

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
