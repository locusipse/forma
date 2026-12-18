package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

const (
	fAdr     = "ADR-01a27f54-e1b5-7708-8000-000000000008"
	fAdrOld  = "ADR-01a27f54-e1b5-7709-8000-000000000009"
	fAdrNew  = "ADR-01a27f54-e1b5-770d-8000-00000000000d"
	fQuest   = "Q-01a27f54-e1b5-770a-8000-00000000000a"
	fProp    = "PROP-01a27f54-e1b5-770b-8000-00000000000b"
	fSys     = "SYS-01a27f54-e1b5-7702-8000-000000000002"
	fService = "SVC-01a27f54-e1b5-7703-8000-000000000003"
)

// recordFolderProject is the valid folder graph with a second decision, so a
// decision can be superseded by it.
func recordFolderProject(t *testing.T) string {
	t.Helper()
	dir := testutil.Copy(t, folderGraph)
	testutil.Write(t, dir, map[string]string{"graph/" + fAdrNew + "/node.json": `{
  "forma": "node",
  "version": 1,
  "id": "` + fAdrNew + `",
  "kind": "decision",
  "name": "use-postgres",
  "parent": "` + fSys + `",
  "status": "accepted",
  "about": [
    "` + fService + `"
  ],
  "files": []
}
`})
	return dir
}

func manifestOf(t *testing.T, dir, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "graph", id, "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRecordMovesInFolders(t *testing.T) {
	tests := []struct {
		name   string
		id     string
		args   []string // before the folder: flags; after: ref, status
		ref    string
		status string
		from   string // text of the manifest that is replaced
		to     string
	}{
		{"an open question is answered", fQuest, nil, "reminder-timing", "answered",
			`"status": "open"`, `"status": "answered"`},
		{"an open proposal is accepted", fProp, nil, "catalog.add-reservations", "accepted",
			`"status": "open"`, `"status": "accepted"`},
		{"an open proposal is rejected", fProp, nil, "catalog.add-reservations", "rejected",
			`"status": "open"`, `"status": "rejected"`},
		{"a reference by the ending of its ID", fQuest, nil, "00000000000a", "answered",
			`"status": "open"`, `"status": "answered"`},
		{"an accepted decision is superseded", fAdr, []string{"--by", "catalog.use-postgres"}, "catalog.use-sqlite", "superseded",
			"\"status\": \"accepted\",\n  \"about\": [\n    \"" + fService + "\"\n  ],\n",
			"\"status\": \"superseded\",\n  \"about\": [\n    \"" + fService + "\"\n  ],\n  \"supersededBy\": \"" + fAdrNew + "\",\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := recordFolderProject(t)
			before := manifestOf(t, dir, tt.id)
			if !strings.Contains(before, tt.from) {
				t.Fatalf("the fixture lacks %q:\n%s", tt.from, before)
			}
			others := map[string]string{}
			for _, id := range []string{fAdr, fAdrOld, fAdrNew, fQuest, fProp, fSys, fService} {
				others[id] = manifestOf(t, dir, id)
			}
			args := append([]string{"record"}, tt.args...)
			args = append(args, dir, tt.ref, tt.status)
			code, out, errw := run(args...)
			if code != ExitOK || errw != "" || !strings.Contains(out, tt.status) {
				t.Fatalf("exit %d\n%s%s", code, out, errw)
			}
			// every other byte of the manifest is the same
			if got, want := manifestOf(t, dir, tt.id), strings.Replace(before, tt.from, tt.to, 1); got != want {
				t.Errorf("manifest:\n%s\nwant:\n%s", got, want)
			}
			for id, was := range others {
				if id != tt.id && manifestOf(t, dir, id) != was {
					t.Errorf("%s changed", id)
				}
			}
			if code, out, errw := run("lint", dir); code != ExitOK || !strings.Contains(out, "0 errors, 0 warnings") || errw != "" {
				t.Errorf("the graph does not lint afterwards: exit %d\n%s%s", code, out, errw)
			}
		})
	}
}

func TestRecordRefusalsInFolders(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		contains string
	}{
		{"a question cannot be accepted", []string{"reminder-timing", "accepted"}, "a question moves from open to answered"},
		{"a proposal cannot be answered", []string{"catalog.add-reservations", "answered"}, "a proposal moves from open to accepted or rejected"},
		{"a decision cannot be accepted again", []string{"catalog.use-sqlite", "accepted"}, "a decision moves from accepted to superseded"},
		{"an unknown status", []string{"reminder-timing", "closed"}, `not to "closed"`},
		{"a superseded decision stays so", []string{"--by", "catalog.use-sqlite", "catalog.plain-files", "superseded"}, "no move leaves"},
		{"a decision needs the one that replaces it", []string{"catalog.use-sqlite", "superseded"}, "give --by <ref>"},
		{"a decision is not replaced by a proposal", []string{"--by", "catalog.add-reservations", "catalog.use-sqlite", "superseded"}, "names another decision"},
		{"a decision is not replaced by itself", []string{"--by", "catalog.use-sqlite", "catalog.use-sqlite", "superseded"}, "names another decision"},
		{"by names no node", []string{"--by", "catalog.nothing", "catalog.use-sqlite", "superseded"}, "--by: no node"},
		{"by is for decisions", []string{"--by", "catalog.use-sqlite", "reminder-timing", "answered"}, "--by is for a decision"},
		{"a service is no record", []string{"catalog.store", "accepted"}, "not a record"},
		{"the product is no record", []string{"lending-desk", "accepted"}, "not a record"},
		{"an unknown reference", []string{"catalog.nothing", "answered"}, "no node is named"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := recordFolderProject(t)
			before := graphManifests(t, dir)
			args := append([]string{"record"}, tt.args[:len(tt.args)-2]...)
			args = append(args, dir, tt.args[len(tt.args)-2], tt.args[len(tt.args)-1])
			code, out, errw := run(args...)
			if code != ExitProblems || out != "" || !strings.Contains(errw, tt.contains) {
				t.Errorf("exit %d, want %d; stdout %q stderr %q, want %q", code, ExitProblems, out, errw, tt.contains)
			}
			if after := graphManifests(t, dir); after != before {
				t.Error("a file changed")
			}
		})
	}
}

func graphManifests(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	files, _ := filepath.Glob(filepath.Join(dir, "graph", "*", "node.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString(f + "\n" + string(b))
	}
	return all.String()
}

// A decision that others cite is superseded once their citations say so; a
// citation that does not say so leaves the manifest as it was.
func TestRecordSupersedesACitedDecisionInFolders(t *testing.T) {
	dir := recordFolderProject(t)
	cites := func(superseded string) string {
		return `{"forma":"node","version":1,"id":"` + fProp + `","kind":"proposal","name":"add-reservations","parent":"` + fSys +
			`","status":"open","about":["FEAT-01a27f54-e1b5-7706-8000-000000000006"],"cites":[{"ref":"` + fAdr + `"` + superseded + `}],"files":[]}`
	}
	testutil.Write(t, dir, map[string]string{"graph/" + fProp + "/node.json": cites("")})
	before := graphManifests(t, dir)
	code, out, errw := run("record", "--by", "catalog.use-postgres", dir, "catalog.use-sqlite", "superseded")
	if code != ExitProblems || out != "" || !strings.Contains(errw, "[uncited-supersede]") || !strings.Contains(errw, `"superseded": true`) ||
		!strings.Contains(errw, "is unchanged") {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	if graphManifests(t, dir) != before {
		t.Error("a file changed")
	}
	testutil.Write(t, dir, map[string]string{"graph/" + fProp + "/node.json": cites(`,"superseded":true`)})
	code, out, errw = run("record", "--by", "catalog.use-postgres", dir, "catalog.use-sqlite", "superseded")
	if code != ExitOK || errw != "" || !strings.Contains(out, "accepted -> superseded") {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("lint:\n%s", out)
	}
}

func TestRecordMovesOnceInFolders(t *testing.T) {
	dir := recordFolderProject(t)
	if code, _, errw := run("record", dir, "reminder-timing", "answered"); code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	before := graphManifests(t, dir)
	code, _, errw := run("record", dir, "reminder-timing", "answered")
	if code != ExitProblems || !strings.Contains(errw, `status "answered", which no move leaves`) {
		t.Errorf("exit %d %q", code, errw)
	}
	if graphManifests(t, dir) != before {
		t.Error("a file changed")
	}
}

// A graph with lint errors is not changed.
func TestRecordRefusesAFolderGraphWithErrors(t *testing.T) {
	dir := recordFolderProject(t)
	testutil.Write(t, dir, map[string]string{"graph/" + fService + "/extra.md": "x\n"})
	before := graphManifests(t, dir)
	code, _, errw := run("record", dir, "reminder-timing", "answered")
	if code != ExitProblems || !strings.Contains(errw, "no record is changed") {
		t.Errorf("exit %d %q", code, errw)
	}
	if graphManifests(t, dir) != before {
		t.Error("a file changed")
	}
}
