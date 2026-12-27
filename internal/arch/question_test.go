package arch

import (
	"errors"
	"os"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// A question that would leave the graph with errors is not written. ReadQuestion
// lets none through, so it is given here as it would not be read.
func TestAskWritesNothingThatWouldNotLint(t *testing.T) {
	dir, err := Dir(testutil.Copy(t, "../../examples/graph/game-engine"))
	if err != nil {
		t.Fatal(err)
	}
	g, problems, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = g.Ask(Question{About: []string{"engine"}, Options: []string{"yes"}, Undo: "free"}, problems)
	var refused *Refusal
	if !errors.As(err, &refused) || refused.Kind != RefusedGraph {
		t.Fatalf("%v", err)
	}
	if after, err := os.ReadDir(dir); err != nil || len(after) != len(before) {
		t.Errorf("%d folders, not %d: %v", len(after), len(before), err)
	}
}
