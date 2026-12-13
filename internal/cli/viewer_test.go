package cli

import (
	"flag"
	"os"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the viewer's fixture from forma graph")

// The viewer's tests read viewer/testdata/tic-tac-toe.json. It must be what
// forma graph writes for the example now, so that the JSON contract and
// the viewer cannot drift apart. Run go test ./internal/cli -run
// TestViewerFixture -update after a change to the graph.
func TestViewerFixture(t *testing.T) {
	t.Chdir("../..")
	const fixture = "viewer/testdata/tic-tac-toe.json"
	code, out, errw := run("graph", "examples/intent-maps/tic-tac-toe")
	if code != ExitOK {
		t.Fatalf("graph: exit %d %s", code, errw)
	}
	if *update {
		if err := os.WriteFile(fixture, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != out {
		t.Errorf("%s is not what forma graph writes now; run this test with -update and check the viewer", fixture)
	}
}
