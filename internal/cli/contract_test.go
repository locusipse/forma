package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/testutil"
)

// The commit a builder writes and the answer of forma units are a contract with
// builders. testdata/contract holds one of each: a builder keeps the same files
// and tests its side against them. A change to either file here changes what a
// builder must write or read.
const contractDir = "../../testdata/contract"

const (
	contractProductID = "PROD-01a27f54-e1b4-7c16-8ac0-000000000000"
	shelfID           = "LIB-01a27f54-f150-72ca-a144-000000000006"
	deskID            = "LIB-01a27f54-f150-72cd-a144-000000000009"
	questionID        = "Q-01a27f54-f150-72c9-a144-000000000005"
)

// contractProject is a project whose graph, code and commits are the same in
// every run, but for the project's ID and the folders: desk, and two, which has
// no commit and so a problem. The second folder returned is two's.
func contractProject(t *testing.T) (project.Project, string, string) {
	t.Helper()
	h, _ := projectSetup(t)
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-02T03:04:05Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-02T03:04:05Z")
	code := filepath.Join(realDir(t), "desk")
	gitIn(t, realDir(t), "init", "-q", "-b", "main", code)
	gitIn(t, code, "commit", "-qm", "start", "--allow-empty")
	p, err := h.Create(code, "desk", "")
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(filepath.Dir(code), "two")
	gitIn(t, filepath.Dir(code), "init", "-q", "-b", "main", second)
	if _, err := h.Add(p.ID, second, "two"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(p.Dir, "graph")); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, p.Dir, map[string]string{
		"graph/" + contractProductID + "/node.json": `{"forma":"node","version":1,"id":"` + contractProductID + `","kind":"product","name":"desk","files":[]}`,
		"graph/placement.json": `{"forma":"placement","version":1,"places":[
			{"node":"` + modelID + `","repository":"desk","path":"model/","language":"go"},
			{"node":"` + searchID + `","repository":"desk","path":"search/","language":"go"},
			{"node":"` + loansID + `","repository":"desk","path":"loans/","language":"go"},
			{"node":"` + shelfID + `","repository":"two","path":"shelf/","language":"go"}]}`,
	})
	addDesignNode(t, p, modelID, "data-model", "model", ",\"exposes\":[{\"names\":[\"Book\"]}],\"invariants\":[\"`test -f model/book.go` succeeds\"]")
	addDesignNode(t, p, searchID, "library", "search", `,"requires":[{"node":"`+modelID+`","uses":[{"name":"Book"}]}],"exposes":[{"names":["find"],"budget":{"measure":"One search","under":"5ms"}}],"invariants":["Search never writes."]`)
	addDesignNode(t, p, loansID, "service", "loans", `,"requires":[{"node":"`+searchID+`","uses":[{"name":"find"}]}],"exposes":[{"names":["lend"]}]`)
	addDesignNode(t, p, shelfID, "library", "shelf", `,"exposes":[{"names":["put"]}],"invariants":["A shelf holds one book once."]`)
	addDesignNode(t, p, featureID, "feature", "borrow", `,"audience":"product","requires":[{"node":"`+searchID+`","uses":[{"name":"find"}]},{"node":"`+loansID+`","uses":[{"name":"lend"}]}],"accept":[{"name":"A loan is made.","given":["a book"],"when":["it is borrowed"],"then":["there is a loan"]}]`)
	mustRun(t, "lint", p.Dir)
	gitIn(t, p.Dir, "add", "-A")
	gitIn(t, p.Dir, "commit", "-qm", "graph")
	return p, code, second
}

func TestTheContractWithABuilder(t *testing.T) {
	p, code, second := contractProject(t)
	message := readFile(t, filepath.Join(contractDir, "commit.txt"))
	gitIn(t, code, "checkout", "-q", "-b", "forma/build-1")
	testutil.Write(t, code, map[string]string{"search/find.go": "package search\n"})
	gitIn(t, code, "add", "-A")
	file, err := filepath.Abs(filepath.Join(contractDir, "commit.txt"))
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, code, "commit", "-q", "--cleanup=verbatim", "-F", file)
	gitIn(t, code, "checkout", "-q", "main")
	if got := gitIn(t, code, "log", "-1", "--format=%B", "forma/build-1"); got != message+"\n" {
		t.Fatalf("the message as git holds it: %q", got)
	}

	// Results of another runner, which the answer passes on.
	graph := unitsAnswer(t, p.ID).Graph
	results := filepath.Join(t.TempDir(), "results.json")
	testutil.Write(t, filepath.Dir(results), map[string]string{"results.json": fmt.Sprintf(
		`{"forma":"results","version":1,"graph":%q,"runner":"a builder","results":[{"id":%q,"status":"pass"}]}`, graph, searchID+":invariant:1")})
	mustRun(t, "results", p.Dir, results)

	exit, out, errs := run("units", "--spec", "model", p.ID)
	if exit != ExitOK || errs != "" {
		t.Fatalf("exit %d: %s", exit, errs)
	}
	// What differs from run to run.
	got := strings.NewReplacer(p.ID, "PRJ-00000000-0000-0000-0000-000000000000", p.Dir, "/abs/desk-project", code, "/abs/desk", second, "/abs/two").Replace(out)
	kept := filepath.Join(contractDir, "units.json")
	if *update {
		if err := os.WriteFile(kept, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := readFile(t, kept); got != want {
		t.Errorf("forma units answers otherwise than %s (-update rewrites it):\n%s", kept, got)
	}
	// And the commit was read: the unit is built, as its message says.
	var answer struct {
		Units []struct {
			Unit, ID, Key string
			Built         struct {
				State   string
				Amended bool
				Read    []string
				Results []struct{ ID, Status string }
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatal(err)
	}
	for _, u := range answer.Units {
		if u.Unit != "search" {
			want := map[string]string{"model": "never", "loans": "never", "shelf": "unknown"}[u.Unit]
			if u.Built.State != want {
				t.Errorf("%s is %s, not %s", u.Unit, u.Built.State, want)
			}
			continue
		}
		b := u.Built
		if b.State != "built" || b.Amended || len(b.Results) != 2 || len(b.Read) != 2 {
			t.Errorf("search: %+v", b)
		}
		for _, line := range []string{"Forma-Unit: " + u.ID + "\n", "Forma-Key: " + u.Key + "\n"} {
			if !strings.Contains(message, line) {
				t.Errorf("commit.txt has no %q", line)
			}
		}
	}
}

func unitsAnswer(t *testing.T, args ...string) unitsReport {
	t.Helper()
	var answer unitsReport
	if err := json.Unmarshal([]byte(mustRun(t, append([]string{"units"}, args...)...)), &answer); err != nil {
		t.Fatal(err)
	}
	return answer
}

// A builder reads forma green --json too. green.json is of a cluster that is not
// green, with a gap, an open record and a stale spec; green-yes.json is of one
// that is.
func TestTheContractOfGreen(t *testing.T) {
	p, _, _ := contractProject(t)
	// A library with no eval is a gap, and a question about it is open.
	addDesignNode(t, p, deskID, "library", "desk-rules", `,"exposes":[{"names":["allow"]}]`)
	mustRun(t, "spec", p.Dir)
	check := func(file string, want int, node string) greenReport {
		t.Helper()
		exit, out, errs := run("green", "--json", p.Dir, node)
		if exit != want || errs != "" {
			t.Fatalf("green %s: exit %d: %s%s", node, exit, out, errs)
		}
		kept := filepath.Join(contractDir, file)
		if *update {
			if err := os.WriteFile(kept, []byte(out), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if answer := readFile(t, kept); out != answer {
			t.Errorf("forma green answers otherwise than %s (-update rewrites it):\n%s", kept, out)
		}
		var report greenReport
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	if r := check("green-yes.json", ExitOK, "model"); !r.Green || r.Node == nil {
		t.Errorf("%+v", r)
	}

	addDesignNode(t, p, questionID, "question", "which", `,"status":"open","about":["`+deskID+`"],"options":["a","b"]`)
	rules := filepath.Join(p.Dir, "graph", deskID, "node.json")
	if err := os.WriteFile(rules, []byte(strings.Replace(readFile(t, rules), "It is desk-rules.", "It says who may borrow.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	r := check("green.json", ExitProblems, "desk-rules")
	if r.Green || len(r.Missing.Gaps) == 0 || len(r.Missing.Records) != 1 || len(r.Missing.Specs) != 1 || r.Missing.Specs[0].State != "stale" {
		t.Errorf("%+v", r.Missing)
	}
}
