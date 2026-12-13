package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	code := Run(args, &out, &errw)
	return code, out.String(), errw.String()
}

func TestValidateExitCodes(t *testing.T) {
	if code, out, _ := run("validate", "../../examples/intent-maps/tic-tac-toe"); code != ExitOK || !strings.Contains(out, "0 errors") {
		t.Errorf("tic-tac-toe: exit %d\n%s", code, out)
	}
	code, out, _ := run("validate", "--json", "../validate/testdata/violations")
	if code != ExitProblems {
		t.Errorf("violations: exit %d", code)
	}
	var res struct {
		Problems []struct {
			File   string `json:"file"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
			Code   string `json:"code"`
		} `json:"problems"`
		Parked []struct{ Feature string } `json:"parked"`
		OK     bool                       `json:"ok"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if res.OK || len(res.Problems) != 9 || len(res.Parked) != 1 || res.Parked[0].Feature != "share-link" {
		t.Errorf("unexpected JSON result: %+v", res)
	}
	for _, p := range res.Problems {
		if p.File == "" || p.Line == 0 || p.Column == 0 {
			t.Errorf("problem without a position: %+v", p)
		}
	}
	if code, _, _ := run("validate", "no/such/dir"); code != ExitUsage {
		t.Errorf("missing folder: exit %d", code)
	}
	if code, _, _ := run("nope"); code != ExitUsage {
		t.Errorf("unknown command: exit %d", code)
	}
}

func TestFmt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "features.kdl")
	os.WriteFile(path, []byte("feature \"f\" {\n  in \"a\"\n  accept \"x\"\n}\n"), 0o644)
	if code, out, _ := run("fmt", "--check", dir); code != ExitProblems || !strings.Contains(out, path) {
		t.Errorf("--check: exit %d\n%s", code, out)
	}
	if code, out, _ := run("fmt", dir); code != ExitOK || !strings.Contains(out, "assigned id f.1") {
		t.Errorf("fmt: exit %d\n%s", code, out)
	}
	got, _ := os.ReadFile(path)
	if want := "feature \"f\" {\n    in \"a\"\n    accept \"x\" id=\"f.1\"\n}\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if code, _, _ := run("fmt", "--check", dir); code != ExitOK {
		t.Errorf("--check after fmt: exit %d", code)
	}
}

func TestPartitionCommand(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"intent/map.kdl", "intent/features.kdl", "targets/terminal-c.kdl", "targets/web.kdl"} {
		b, err := os.ReadFile(filepath.Join("../../examples/intent-maps/tic-tac-toe", f))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	if code, _, errw := run("partition", dir); code != ExitUsage || !strings.Contains(errw, "--for") {
		t.Errorf("two targets and no --for: exit %d %s", code, errw)
	}
	code, out, _ := run("partition", dir, "--for", "terminal-c")
	if code != ExitOK || !strings.Contains(out, "6 units") || !strings.Contains(out, "6 units need cases") {
		t.Fatalf("partition: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "partition", "terminal-c.prompts", "place-mark.md")); err != nil {
		t.Errorf("no prompt bundle: %v", err)
	}
	if code, _, _ := run("partition", dir, "--for", "terminal-c", "--check"); code != ExitOK {
		t.Errorf("--check after partition: exit %d", code)
	}
	if code, out, _ := run("validate", dir); code != ExitOK {
		t.Errorf("validate with a fresh partition: exit %d\n%s", code, out)
	}
	features := filepath.Join(dir, "intent", "features.kdl")
	b, _ := os.ReadFile(features)
	os.WriteFile(features, []byte(strings.Replace(string(b), "turn passes", "turn moves on", 1)), 0o644)
	if code, out, _ := run("validate", dir); code != ExitProblems || !strings.Contains(out, "stale-partition") {
		t.Errorf("validate with a stale partition: exit %d\n%s", code, out)
	}
}

func TestProjectCommand(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"intent/map.kdl", "intent/features.kdl", "targets/terminal-c.kdl"} {
		b, _ := os.ReadFile(filepath.Join("../../examples/intent-maps/tic-tac-toe", f))
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	if code, _, errw := run("project", dir, "--shape", "spec-kit"); code != ExitUsage || !strings.Contains(errw, "forma partition") {
		t.Errorf("no partition yet: exit %d %s", code, errw)
	}
	run("partition", dir)
	code, out, errw := run("project", dir, "--shape", "spec-kit")
	if code != ExitOK || !strings.Contains(out, "wrote 19 files") {
		t.Fatalf("project: exit %d\n%s%s", code, out, errw)
	}
	if code, _, errw := run("project", dir, "--shape", "nope"); code != ExitUsage || !strings.Contains(errw, "spec-kit, openspec") {
		t.Errorf("unknown shape: exit %d %s", code, errw)
	}
	features := filepath.Join(dir, "intent", "features.kdl")
	b, _ := os.ReadFile(features)
	os.WriteFile(features, []byte(strings.Replace(string(b), "turn passes", "turn moves on", 1)), 0o644)
	if code, _, errw := run("project", dir, "--shape", "spec-kit"); code != ExitProblems || !strings.Contains(errw, "stale-partition") {
		t.Errorf("stale partition: exit %d %s", code, errw)
	}
	os.WriteFile(features, append([]byte("draft\n"), b...), 0o644)
	if code, _, errw := run("project", dir, "--shape", "spec-kit"); code != ExitProblems || !strings.Contains(errw, "draft") {
		t.Errorf("draft map: exit %d %s", code, errw)
	}
}
