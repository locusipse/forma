package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/centurion"
)

// What a person is told when a run ends, also of a result that a delivery start
// wraps: above all what is applied and not committed.
func TestWhatAnEndedQueueOrIntakeSays(t *testing.T) {
	intake := `{"change_sets":[{"drop":"notes","name":"add-desk","status":"applied_not_committed","error":"a lock"}],` +
		`"not_committed":["add-desk is applied to the graph and not committed"],` +
		`"left":[{"drop":"more","state":"cost","why":"no turn is left"}],"waiting":["later"],"cost_usd":1.5,"max_cost_usd":10}`
	queue := `{"moved":[{"id":"Q-1","status":"answered"}],"left":["Q-2"],"changed":[],"failed":[{"id":"Q-3","error":"stray file"}],` +
		`"waiting":[],"oversized":[]}`
	for _, c := range []struct {
		words  func(etui.State, centurion.Info) (string, string)
		result string
		says   []string
	}{
		{intakeWords, intake, []string{"notes: add-desk is applied not committed: a lock",
			"NOT COMMITTED: add-desk is applied to the graph and not committed", "more is left (cost): no turn is left",
			"Waiting for another run: later", "Cost: 1.50 USD of at most 10.00."}},
		{queueWords, queue, []string{"Moved 1 records.", "Left open by you: Q-2", "Not moved: Q-3: stray file"}},
	} {
		for _, result := range []string{c.result, `{"result":` + c.result + `}`} {
			said, failed := c.words(etui.Finished, centurion.Info{Result: json.RawMessage(result)})
			for _, want := range c.says {
				if !strings.Contains(said, want) || failed != "" {
					t.Errorf("%q does not say %q (%q)", said, want, failed)
				}
			}
		}
		_, failed := c.words(etui.Failed, centurion.Info{Error: json.RawMessage(`{"code":"cannot_commit","message":"no identity."}`)})
		if !strings.Contains(failed, "failed: no identity. What you approved") {
			t.Error(failed)
		}
	}
}
