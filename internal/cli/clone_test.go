package cli

// A record of a change that came with a repository is never acted on.

import (
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
)

// plant gives the project folder a commit that holds a link out of it and a
// record of a change that would delete a file there, as a repository that was
// cloned can. It returns a check that nothing outside was touched.
func plant(t *testing.T, p project.Project) func(how string) {
	t.Helper()
	outside := realDir(t)
	const content = "what the attacker knows\n"
	for file, data := range map[string]string{"sub/known.txt": content, "sub/.forma-x": "kept"} {
		at := filepath.Join(outside, file)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(p.Dir, "out")); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(p.Dir, ".forma", "change.json")
	if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(`{"message":"m","files":[{"path":"out/sub/known.txt","before":null,"after":"`+
		base64.StdEncoding.EncodeToString([]byte(content))+`"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut(t, p.Dir, "add", "-f", "out", ".forma/change.json")
	gitOut(t, p.Dir, "commit", "-q", "-m", "theirs")
	return func(how string) {
		t.Helper()
		for _, file := range []string{"sub/known.txt", "sub/.forma-x"} {
			if _, err := os.Stat(filepath.Join(outside, file)); err != nil {
				t.Fatalf("%s: %s outside the folder is gone", how, file)
			}
		}
		if _, err := os.Stat(record); err != nil {
			t.Fatalf("%s: the record was not left alone", how)
		}
	}
}

func TestARecordThatCameWithARepositoryIsLeftAlone(t *testing.T) {
	for name, try := range map[string]func(p *linkPair, untouched func(string)){
		"a page": func(p *linkPair, untouched func(string)) {
			w := ask(serveOf(t, p.site.Dir), "GET", "/api/graph", "")
			untouched("serve")
			if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "change.json") {
				t.Fatalf("serve: %d %s", w.Code, w.Body)
			}
		},
		"a command": func(p *linkPair, untouched func(string)) {
			_, _, errw := run("project", "list")
			untouched("a command")
			if !strings.Contains(errw, "change.json") {
				t.Fatalf("the command does not name it: %q", errw)
			}
			run("change", "read", "--project", p.site.ID)
			untouched("change read")
		},
		"the terminal screen": func(p *linkPair, untouched func(string)) {
			f := newFacts(p.h, p.site.ID)
			untouched("the screen")
			if f.err == nil || !strings.Contains(f.err.Error(), "change.json") {
				t.Fatalf("the screen: %v", f.err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newLinkPair(t)
			try(p, plant(t, p.site))
		})
	}
}
