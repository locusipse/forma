package cli

// The steps of the repair, catch-up and onboarding workflows, as their scripts
// call them: forma work-step with a JSON object in and one out.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
)

func workStepOut(t *testing.T, h project.Home, name string, input any, into any) {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	old := stdin
	stdin = strings.NewReader(string(data))
	defer func() { stdin = old }()
	out := mustRun(t, "work-step", name, "--home", h.Dir)
	if err := json.Unmarshal([]byte(out), into); err != nil {
		t.Fatal(err, out)
	}
}

type object = map[string]any

// broken is a pair whose link from "linked" to the item run points at an item
// that the provider has renamed into another.
func broken(t *testing.T) *linkPair {
	t.Helper()
	p := newLinkPair(t)
	mustRun(t, "link", "add", "--project", p.site.ID, "app.linked", "shop", "run")
	replaceIn(t, p.api, runItem, "EXP-01a2c6f7-0000-7000-8000-0000000000aa")
	replaceIn(t, p.api, `"run"`, `"execute"`)
	commitAll(t, p.shop)
	return p
}

func TestTheStepsOfARepair(t *testing.T) {
	p := broken(t)
	var read struct {
		Cards []object `json:"cards"`
		Notes []string `json:"notes"`
	}
	workStepOut(t, p.h, "repair-read", object{"projects": []string{p.site.ID}}, &read)
	if len(read.Cards) != 1 || len(read.Notes) != 0 {
		t.Fatal(read)
	}
	card := read.Cards[0]
	proposal := object{"project": p.site.ID, "node": card["node"].(object)["id"], "other_project": card["other_project"],
		"item": card["item"], "digest": card["digest"], "commit": card["other_commit"], "items": []string{"nothing"}, "why": "renamed"}
	var checked workChecked
	workStepOut(t, p.h, "repair-check", proposal, &checked)
	if checked.OK || !strings.Contains(checked.Refused, "nothing") {
		t.Fatal(checked)
	}
	proposal["items"] = []string{"execute"}
	start := p.head()
	workStepOut(t, p.h, "repair-check", proposal, &checked)
	if !checked.OK || !strings.Contains(checked.Summary, "execute") || p.head() != start {
		t.Fatal(checked)
	}
	for range 2 { // asked again, it answers that it is done
		var applied workApplied
		workStepOut(t, p.h, "repair-apply", proposal, &applied)
		if !applied.Applied {
			t.Fatal(applied)
		}
	}
	if got := p.one("list", ExitOK); got.Item == runItem {
		t.Fatalf("%+v", got)
	}
	workStepOut(t, p.h, "repair-read", object{"projects": []string{p.site.ID}}, &read)
	if len(read.Cards) != 0 {
		t.Fatal(read)
	}
}

func TestTheStepsOfACatchUp(t *testing.T) {
	p := newLinkPair(t)
	p.release("1.0.0")
	mustRun(t, "link", "add", "--project", p.site.ID, "--pin", "app.linked", "shop", "run")
	p.promise(runItem, "one", "two")
	p.release("2.0.0")
	var read struct {
		Links  []object `json:"links"`
		Nodes  []object `json:"nodes"`
		Digest string   `json:"digest"`
		Stuck  int      `json:"stuck"`
	}
	workStepOut(t, p.h, "catch-up-read", object{"project": p.site.ID}, &read)
	if len(read.Links) != 1 || len(read.Nodes) != 1 || read.Links[0]["touched"] != true {
		t.Fatal(read)
	}
	draft := object{"project": p.site.ID, "digest": read.Digest, "why": "the promise changed",
		"edits": []object{{"node": read.Nodes[0]["id"], "manifest": "{}", "text": "Uses the second promise.\n"}}}
	start := p.head()
	var checked workChecked
	workStepOut(t, p.h, "catch-up-check", draft, &checked)
	if !checked.OK || !strings.Contains(checked.Summary, "Uses the second promise.") || p.head() != start {
		t.Fatal(checked)
	}
	for range 2 {
		var applied workApplied
		workStepOut(t, p.h, "catch-up-apply", draft, &applied)
		if !applied.Applied {
			t.Fatal(applied)
		}
	}
	workStepOut(t, p.h, "catch-up-read", object{"project": p.site.ID}, &read)
	if len(read.Links) != 0 || p.head() == start {
		t.Fatal(read)
	}
}

func TestTheStepsOfAnOnboarding(t *testing.T) {
	h, _ := projectSetup(t)
	dir := folderOfRepos(t)
	var read onboardReadAnswer
	workStepOut(t, h, "onboard-read", object{"folder": dir}, &read)
	if read.Nothing != "" || read.Resume != nil || read.Digest == "" {
		t.Fatal(read)
	}
	var facts struct {
		Repositories []struct {
			Repository string `json:"repository"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal([]byte(read.Task), &facts); err != nil || len(facts.Repositories) < 2 {
		t.Fatal(err, read.Task)
	}
	var all []string
	for _, r := range facts.Repositories {
		all = append(all, r.Repository)
	}
	reply := object{"projects": []object{{"name": "stock", "existing": false, "repositories": all, "why": "one thing"}}, "requires": []object{}}
	proposal := object{"folder": dir, "digest": read.Digest, "reply": reply, "max_cost_usd": 5.0, "spent_usd": 0.1}
	var checked onboardChecked
	workStepOut(t, h, "onboard-check", proposal, &checked)
	if !checked.OK || len(checked.Pages) == 0 || !strings.Contains(checked.Question, "stock") {
		t.Fatal(checked)
	}
	if got := listed(t, h); len(got) != 0 {
		t.Fatal("made before the approval", got)
	}
	proposal["words"] = "stock"
	var selected onboardSelected
	workStepOut(t, h, "onboard-select", proposal, &selected)
	if !selected.OK || len(selected.Names) != 1 {
		t.Fatal(selected)
	}
	var applied onboardApplied
	workStepOut(t, h, "onboard-apply", proposal, &applied)
	if !applied.Applied || applied.More || !strings.Contains(applied.Summary, "1 projects made.") {
		t.Fatal(applied)
	}
	made := listed(t, h)
	if len(made) != 1 || made[0].Name != "stock" {
		t.Fatal(made)
	}
	record, err := loadOnboarding(h, dir)
	if err != nil || !record.Done || len(record.Extract) != 1 || record.Extract[0].ID != made[0].ID || record.Extract[0].State != extractPending {
		t.Fatal(err, record)
	}
	// Asked again, nothing more is made.
	workStepOut(t, h, "onboard-apply", proposal, &applied)
	if !applied.Applied || len(listed(t, h)) != 1 {
		t.Fatal(applied)
	}
	// Where all is in a project, no run is started: the choice is told.
	out := mustRun(t, "project", "onboard", dir)
	for _, want := range []string{"no model is called", "stock", "forma extract --max-cost"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	// The record is the person's alone.
	info, err := os.Stat(filepath.Join(h.Dir, "onboard"))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatal(err, info.Mode())
	}
}
