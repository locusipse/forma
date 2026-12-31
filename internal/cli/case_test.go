package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder that was onboarded is the same one by another spelling: what was
// chosen for it is still there, and no second plan is made of it.
func TestAnOnboardedFolderIsKnownHoweverItIsSpelled(t *testing.T) {
	h, _ := projectSetup(t)
	dir := folderOfRepos(t)
	// The last part is a number: the name above it has the letters.
	above := filepath.Dir(dir)
	other := filepath.Join(filepath.Dir(above), strings.ToUpper(filepath.Base(above)), filepath.Base(dir))
	if other == dir {
		t.Fatalf("%s has no other spelling", dir)
	}
	a, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.Stat(other); err != nil || !os.SameFile(a, b) {
		t.Skip("this disk tells letter case apart")
	}
	var read onboardReadAnswer
	workStepOut(t, h, "onboard-read", object{"folder": dir}, &read)
	reply := object{"projects": []object{{"name": "stock", "existing": false, "repositories": repositoriesOf(t, read), "why": "one thing"}}, "requires": []object{}}
	proposal := object{"folder": dir, "digest": read.Digest, "reply": reply, "max_cost_usd": 5.0, "spent_usd": 0.1, "words": "stock"}
	var applied onboardApplied
	workStepOut(t, h, "onboard-apply", proposal, &applied)
	if !applied.Applied {
		t.Fatal(applied)
	}
	for _, spelled := range []string{dir, other} {
		out := mustRun(t, "project", "onboard", spelled)
		if !strings.Contains(out, "forma extract --max-cost") {
			t.Errorf("as %s:\n%s", spelled, out)
		}
	}
}

func repositoriesOf(t *testing.T, read onboardReadAnswer) (all []string) {
	t.Helper()
	var facts struct {
		Repositories []struct {
			Repository string `json:"repository"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal([]byte(read.Task), &facts); err != nil {
		t.Fatal(err, read.Task)
	}
	for _, r := range facts.Repositories {
		all = append(all, r.Repository)
	}
	return all
}

// A limit that is no amount of money is refused by every command that takes one,
// before anything is looked for.
func TestALimitThatIsNoAmountIsRefused(t *testing.T) {
	projectSetup(t)
	t.Chdir(codeRepo(t, "shop"))
	mustRun(t, "project", "new")
	folder := folderOfRepos(t)
	for _, command := range [][]string{{"repair"}, {"repair", "--all"}, {"catch-up", "--project", "shop"}, {"project", "onboard", folder},
		{"project", "start", "a prompt"}, {"intake"}, {"intake", "--run", "x"}, {"extract"}, {"extract", "--stop"}} {
		for _, limit := range []string{"inf", "+Inf", "-inf", "nan", "0", "-1"} {
			args := append(append([]string{}, command...), "--max-cost="+limit)
			if command[len(command)-1] == "a prompt" {
				args = []string{"project", "start", "--max-cost=" + limit, "a prompt"}
			}
			if code, _, errw := run(args...); code != ExitUsage || !strings.Contains(errw, "--max-cost") {
				t.Errorf("%v: exit %d %q", args, code, errw)
			}
		}
	}
}
