package cli

// What keeps the repair, catch-up and onboarding steps from doing what was not
// approved.

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/folder"
	"github.com/locusipse/forma/internal/project"
)

// repairOf is the proposal that the repair steps take for the broken pair.
func repairOf(t *testing.T, p *linkPair) object {
	t.Helper()
	var read struct {
		Cards []object `json:"cards"`
	}
	workStepOut(t, p.h, "repair-read", object{"projects": []string{p.site.ID}}, &read)
	if len(read.Cards) != 1 {
		t.Fatal(read)
	}
	card := read.Cards[0]
	return object{"project": p.site.ID, "node": card["node"].(object)["id"], "other_project": card["other_project"],
		"item": card["item"], "digest": card["digest"], "commit": card["other_commit"], "items": []string{"execute"}, "why": "renamed"}
}

// The node that requires changes after the proposal was made. The other
// project does not move, so only the digest tells.
func TestARepairOfWhatChangedSinceItWasReadIsNotMade(t *testing.T) {
	p := broken(t)
	proposal := repairOf(t, p)
	replaceIn(t, p.linked, `"linked"`, `"joined"`)
	commitAll(t, p.site)
	start := p.head()
	var checked workChecked
	workStepOut(t, p.h, "repair-check", proposal, &checked)
	if checked.OK || !checked.Stale {
		t.Error("check:", checked)
	}
	var applied workApplied
	workStepOut(t, p.h, "repair-apply", proposal, &applied)
	if applied.Applied || p.head() != start {
		t.Error("apply:", applied)
	}
}

func behindPair(t *testing.T, promise string) (*linkPair, object) {
	t.Helper()
	p := newLinkPair(t)
	p.release("1.0.0")
	mustRun(t, "link", "add", "--project", p.site.ID, "--pin", "app.linked", "shop", "run")
	p.promise(runItem, "one", promise)
	p.release("2.0.0")
	var read struct {
		Nodes  []object `json:"nodes"`
		Digest string   `json:"digest"`
	}
	workStepOut(t, p.h, "catch-up-read", object{"project": p.site.ID}, &read)
	return p, object{"project": p.site.ID, "digest": read.Digest, "why": "the promise changed",
		"edits": []object{{"node": read.Nodes[0]["id"], "manifest": "{}", "text": "Uses the new promise.\n"}}}
}

func TestACatchUpOfWhatChangedSinceItWasReadIsNotMade(t *testing.T) {
	p, draft := behindPair(t, "two")
	replaceIn(t, p.linked, `"linked"`, `"joined"`)
	commitAll(t, p.site)
	start := p.head()
	var checked workChecked
	workStepOut(t, p.h, "catch-up-check", draft, &checked)
	if checked.OK || !checked.Stale {
		t.Error("check:", checked)
	}
	var applied workApplied
	workStepOut(t, p.h, "catch-up-apply", draft, &applied)
	if applied.Applied || p.head() != start {
		t.Error("apply:", applied)
	}
}

// The question tells of one commit, and shows marks that turn text around.
func TestTheQuestionsSayWhatIsDone(t *testing.T) {
	p, draft := behindPair(t, "two\u202e")
	var checked workChecked
	workStepOut(t, p.h, "catch-up-check", draft, &checked)
	if !checked.OK || strings.Contains(checked.Summary, "as one commit") || !strings.Contains(checked.Summary, "committed once") {
		t.Error(checked)
	}
	if strings.ContainsRune(checked.Summary, '\u202e') || !strings.Contains(checked.Summary, "[U+202E]") {
		t.Error("a direction mark:", checked.Summary)
	}
}

// One file of each project is kept of what was applied.
func TestOneAppliedCatchUpOfAProjectIsKept(t *testing.T) {
	p, draft := behindPair(t, "two")
	var applied workApplied
	workStepOut(t, p.h, "catch-up-apply", draft, &applied)
	p.promise(runItem, "two", "three")
	p.release("3.0.0")
	var read struct {
		Nodes  []object `json:"nodes"`
		Digest string   `json:"digest"`
	}
	workStepOut(t, p.h, "catch-up-read", object{"project": p.site.ID}, &read)
	next := object{"project": p.site.ID, "digest": read.Digest, "why": "again",
		"edits": []object{{"node": read.Nodes[0]["id"], "manifest": "{}", "text": "Uses the third.\n"}}}
	workStepOut(t, p.h, "catch-up-apply", next, &applied)
	if !applied.Applied {
		t.Fatal(applied)
	}
	kept, _ := filepath.Glob(filepath.Join(p.h.Dir, workFolder, "catch-up-*"))
	if len(kept) != 1 {
		t.Fatal(kept)
	}
	// The earlier draft is not taken for the one applied last.
	start := p.head()
	workStepOut(t, p.h, "catch-up-apply", draft, &applied)
	if applied.Applied || p.head() != start {
		t.Error(applied)
	}
}

// aPlan is a folder of two repositories and the proposal of one project.
func aPlan(t *testing.T) (project.Home, string, object) {
	t.Helper()
	h, _ := projectSetup(t)
	dir := folderOfRepos(t)
	var read onboardReadAnswer
	workStepOut(t, h, "onboard-read", object{"folder": dir}, &read)
	f, err := folderFacts(h, dir)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, r := range f.Repositories {
		all = append(all, r.Path)
	}
	reply := object{"projects": []object{{"name": "stock", "existing": false, "repositories": all, "why": "one thing"}}, "requires": []object{}}
	return h, dir, object{"folder": dir, "digest": read.Digest, "reply": reply, "max_cost_usd": 5.0, "spent_usd": 0.1, "words": "stock"}
}

func TestAPlanOfAFolderThatChangedIsNotCarriedOut(t *testing.T) {
	h, dir, proposal := aPlan(t)
	more := filepath.Join(dir, "more")
	if err := os.Mkdir(more, 0o755); err != nil {
		t.Fatal(err)
	}
	gitOut(t, more, "--git-dir=.git", "init", "--quiet")
	var checked onboardChecked
	workStepOut(t, h, "onboard-check", proposal, &checked)
	if checked.OK || !checked.Stale {
		t.Error("check:", checked)
	}
	var selected onboardSelected
	workStepOut(t, h, "onboard-select", proposal, &selected)
	if selected.OK || !selected.Stale {
		t.Error("select:", selected)
	}
	var applied onboardApplied
	workStepOut(t, h, "onboard-apply", proposal, &applied)
	if applied.Applied || len(listed(t, h)) != 0 {
		t.Error("apply:", applied)
	}
}

// inTerminal has the extractions run here, each as run does.
func inTerminal(t *testing.T, run func(args []string) int) {
	t.Helper()
	oldTerminal, oldRun := extractionTerminal, runExtraction
	t.Cleanup(func() { extractionTerminal, runExtraction = oldTerminal, oldRun })
	extractionTerminal = func(io.Writer) bool { return true }
	runExtraction = func(args []string, _, _ io.Writer) int { return run(args) }
}

func TestAChosenExtractionIsStartedOnce(t *testing.T) {
	h, dir, proposal := aPlan(t)
	var applied onboardApplied
	workStepOut(t, h, "onboard-apply", proposal, &applied)
	runs := 0
	inTerminal(t, func([]string) int { runs++; return ExitOK })
	extractChosen(h, dir, 5, false, io.Discard, io.Discard)
	extractChosen(h, dir, 5, false, io.Discard, io.Discard)
	// The plan is carried out again, as after a kill.
	record, err := loadOnboarding(h, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := carryOut(h, &record, 0, io.Discard); err != nil {
		t.Fatal(err)
	}
	extractChosen(h, dir, 5, false, io.Discard, io.Discard)
	if runs != 1 || len(record.Extract) != 0 {
		t.Fatal(runs, record.Extract)
	}
	// One that was started and did not end is not started beside itself.
	record.Extract = []chosenExtraction{{Name: "stock", ID: record.Ran[0], USD: 1, State: extractStarted}}
	if err := record.save(h); err != nil {
		t.Fatal(err)
	}
	extractChosen(h, dir, 5, false, io.Discard, io.Discard)
	if runs != 1 {
		t.Fatal(runs)
	}
}

func TestTheSharesStayWithinTheLimit(t *testing.T) {
	h, dir, proposal := aPlan(t)
	var applied onboardApplied
	workStepOut(t, h, "onboard-apply", proposal, &applied)
	record, err := loadOnboarding(h, dir)
	if err != nil || len(record.Extract) != 1 {
		t.Fatal(err, record)
	}
	shares := func() (sum float64) {
		record, err := loadOnboarding(h, dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range record.Extract {
			sum += e.USD
		}
		return sum
	}
	// Carried out again with more spent of the same limit.
	record.Spent = record.Choice.Max - 1
	record.Choice.USD = map[string]float64{"stock": 3}
	record.Choice.Names = []string{"stock"}
	record.Extract = nil
	if _, err := carryOut(h, &record, 0, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := shares(); got > 1 || got == 0 {
		t.Fatal("after the plan:", got)
	}
	// Run with a lower --max-cost.
	var told []string
	inTerminal(t, func(args []string) int { told = args; return ExitUnavailable })
	extractChosen(h, dir, 0.5, true, io.Discard, io.Discard)
	if !slices.Contains(told, "0.50") || shares() > 0.5 {
		t.Fatal(told, shares())
	}
}

// A stop ends the extraction that runs, and no other is started.
func TestAStopStartsNoFurtherExtraction(t *testing.T) {
	h, dir, _ := aPlan(t)
	record := onboarding{Folder: dir, Asked: "a", Done: true, Extract: []chosenExtraction{
		{Name: "one", ID: "PRJ-one", USD: 1, State: extractPending}, {Name: "two", ID: "PRJ-two", USD: 1, State: extractPending}}}
	if err := record.save(h); err != nil {
		t.Fatal(err)
	}
	runs := 0
	inTerminal(t, func([]string) int {
		runs++
		// As forma extract does: it ends on the signal and answers 0.
		ctx, done := signals()
		defer done()
		if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}
		<-ctx.Done()
		return ExitOK
	})
	code := extractChosen(h, dir, 5, false, io.Discard, io.Discard)
	left, err := loadOnboarding(h, dir)
	if err != nil {
		t.Fatal(err)
	}
	if runs != 1 || code == ExitOK || len(left.Extract) != 1 || left.Extract[0].ID != "PRJ-two" || left.Extract[0].State != extractPending {
		t.Fatal(runs, code, left.Extract)
	}
}

// What a person's ignore file leaves out is no change of a project, also in a
// step, whose home is empty.
func TestAStepIgnoresWhatThePersonIgnores(t *testing.T) {
	p := broken(t)
	ignored := filepath.Join(realDir(t), "ignored")
	if err := os.WriteFile(ignored, []byte(".DS_Store\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut(t, p.site.Dir, "config", "--global", "core.excludesFile", ignored)
	if err := os.WriteFile(filepath.Join(p.site.Dir, "graph", ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{}
	if err := identities(input, p.site.Dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", realDir(t))
	old := stdin
	stdin = strings.NewReader(`{"projects":["` + p.site.ID + `"]}`)
	defer func() { stdin = old }()
	out := mustRun(t, "work-step", "repair-read", "--home", p.h.Dir, "--git", input["git"].(string))
	if !strings.Contains(out, `"item"`) {
		t.Fatal(out)
	}
}

func TestOnboardingTellsPlanarAndSaysWhatItLacks(t *testing.T) {
	for _, with := range []bool{true, false} {
		h, _, proposal := aPlan(t)
		var w *withPlanar
		if with {
			w = newWithPlanar(t, standInPlanar(t))
			w.install()
		}
		var applied onboardApplied
		workStepOut(t, h, "onboard-apply", proposal, &applied)
		if !applied.Applied {
			t.Fatal(applied)
		}
		if with {
			if len(w.registry()) != 1 || strings.Contains(applied.Summary, "Planar") {
				t.Fatal(w.registry(), applied.Summary)
			}
		} else if !strings.Contains(applied.Summary, "Planar is not installed") {
			t.Fatal(applied.Summary)
		}
	}
}

// A mark that turns the direction of text is written out, and takes more bytes
// so: what fits is judged by what is shown.
func TestWhatIsShownIsMeasuredWithItsMarksWrittenOut(t *testing.T) {
	marks := strings.Repeat("\u202e", maxSummary/5)
	if _, fits := toShow(marks); fits {
		t.Error("it fits by its own bytes, and not as it is shown")
	}
	if got, fits := toShow("a\u202eb"); !fits || got != "a[U+202E]b" {
		t.Error(got, fits)
	}
	f := &folder.Facts{Folder: "/code"}
	plan := folder.Plan{}
	for range 8 {
		plan.Projects = append(plan.Projects, folder.Planned{Name: "stock", Why: strings.Repeat("\u202e", 1500)})
	}
	plan.Projects = append(plan.Projects, folder.Planned{Name: "one", Why: strings.Repeat("\u202e", 6000)})
	pages := f.Pages(plan, folder.Limits{Max: 5}, marked)
	all := strings.Join(pages, "")
	for i, page := range pages {
		if len(page) > 16_000 || !utf8.ValidString(page) {
			t.Error("page", i, len(page))
		}
	}
	if got, want := strings.Count(all, "[U+202E]"), 8*1500+6000; got != want {
		t.Error("cut:", got, want)
	}
}
