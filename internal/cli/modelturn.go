package cli

// What a run's result says of its model turns: whether one gave nothing, and how
// much of the counted cost no turn reported.

import (
	"fmt"
	"strings"

	"github.com/locusipse/forma/internal/centurion"
)

// turnFacts is what a result holds of them. A run of an earlier version of a
// workflow holds neither.
type turnFacts struct {
	// Unknown is the part of the cost that no turn reported. It is counted for
	// the run's limit as if it was spent.
	Unknown float64 `json:"unknown_usd"`
	// Failed is how the last turn that gave nothing ended, in Centurion's words.
	Failed *struct {
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
	} `json:"model_failed"`
}

// factsOf reads them of an ended run's result, which a delivery start wraps in
// "result".
func factsOf(info centurion.Info) turnFacts {
	var facts turnFacts
	resultOf(info, &facts, func(f turnFacts) bool { return f.Failed != nil || f.Unknown > 0 })
	return facts
}

// why says what became of the turn, as far as Centurion's record tells.
func (f turnFacts) why() string {
	switch outcome := f.Failed.Outcome; {
	case outcome == "vendor_failed", outcome == "invalid_output" && f.Failed.Reason == "invalid_stdout":
		return "the model's program ended with an error, and nothing usable came back"
	case outcome == "backend_unavailable":
		return "the model's program could not be started"
	case outcome == "deadline_exceeded":
		return "the model did not answer in time"
	case outcome == "rate_limited":
		return "the turn was refused for a rate limit"
	case outcome == "budget_exceeded":
		return "the turn reached its limit of cost"
	case outcome == "invalid_output", outcome == "completed":
		return "the model's replies could not be used"
	case outcome == "lost":
		return "the turn was lost: the run stopped before its answer came back"
	}
	return "the turn did not finish"
}

// next says what a person does about a turn that gave nothing. Signing in is
// advised only where the program itself failed: one that answered is signed in.
func (f turnFacts) next() string {
	switch outcome := f.Failed.Outcome; {
	case outcome == "vendor_failed", outcome == "backend_unavailable",
		outcome == "invalid_output" && f.Failed.Reason == "invalid_stdout":
		return "Check that Claude Code is signed in and answers, then run the command again."
	}
	return "Run the command again."
}

// nextWith is next where a command goes on from here: it says that one and no
// other.
func (f turnFacts) nextWith(command string) string {
	if command == "" {
		return f.next()
	}
	if check, ok := strings.CutSuffix(f.next(), ", then run the command again."); ok {
		return check + ". " + command
	}
	return command
}

// costLine says what a run cost. most is the run's limit, or 0 where the result
// does not say it. A cost that no turn reported is not shown as spent: it is
// unknown, and at most what the limit counts.
func costLine(cost, unknown, most float64) string {
	of := ""
	if most > 0 {
		of = fmt.Sprintf(" of at most %.2f", most)
	}
	known := cost - unknown
	switch {
	case unknown <= 0:
		return fmt.Sprintf("Cost: %.2f USD%s.", cost, of)
	case known < 0.005:
		return fmt.Sprintf("Cost: unknown, at most %.2f USD%s.", cost, of)
	}
	return fmt.Sprintf("Cost: unknown: %.2f USD was reported, at most %.2f USD in all%s.", known, cost, of)
}
