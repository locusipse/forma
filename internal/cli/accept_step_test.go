package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// startInput is what forma intake --start-input prints for a folder.
func startInput(t *testing.T, folder string) map[string]string {
	t.Helper()
	var input map[string]string
	if err := json.Unmarshal([]byte(mustRun(t, "intake", "--start-input", folder)), &input); err != nil {
		t.Fatal(err)
	}
	return input
}

// A step of a run has an empty home: what it commits with is in the run's input.
func TestAStepAcceptsAsThePersonWhoStartedTheRun(t *testing.T) {
	folder := proposedProject(t)
	users := startInput(t, folder)["git"]
	t.Setenv("HOME", t.TempDir())
	t.Chdir(folder)

	code, _, errw := run("record", "--ready")
	if code == ExitOK || !strings.Contains(errw, "git has no identity to commit with") {
		t.Errorf("without the input: exit %d %s", code, errw)
	}
	mustRun(t, "record", "--ready", "--git", users)
	mustRun(t, "record", "--git", users, "zero", "accepted")
	if got := strings.TrimSpace(gitIn(t, folder, "log", "-1", "--format=%an <%ae> %cn <%ce> %s")); got !=
		"Person <person@example.com> Person <person@example.com> Accept: zero" {
		t.Errorf("commit: %q", got)
	}
}

func TestWhatCannotCommitIsToldBeforeARun(t *testing.T) {
	folder := proposedProject(t)
	before := graphBytes(t, folder)
	if err := os.Remove(filepath.Join(os.Getenv("HOME"), ".gitconfig")); err != nil {
		t.Fatal(err)
	}
	says := func(words string) {
		t.Helper()
		for _, args := range [][]string{{"intake", "--start-input", folder}, {"record", "--ready", folder}} {
			code, out, errw := run(args...)
			if code == ExitOK || out != "" || !strings.Contains(errw, words) {
				t.Errorf("%v: exit %d %q %s", args, code, out, errw)
			}
		}
	}
	says("git has no identity to commit with")
	t.Setenv("PATH", t.TempDir())
	says("git cannot be run")
	for p, b := range graphBytes(t, folder) {
		if before[p] != b {
			t.Errorf("%s changed", p)
		}
	}
}

// A graph beside its code is committed by the person, so nothing of git is asked.
func TestAGraphBesideCodeNeedsNoGit(t *testing.T) {
	projectSetup(t)
	dir, _ := changedEngine(t)
	t.Setenv("PATH", t.TempDir())
	if got := startInput(t, dir); len(got) != 0 {
		t.Errorf("input: %v", got)
	}
	mustRun(t, "record", "--ready", dir)
}

func TestReadyAndStartInputTakeNoRecordAndNoDrop(t *testing.T) {
	projectSetup(t)
	for _, args := range [][]string{
		{"record", "--ready", "a", "b"},
		{"record", "--ready", "--notes", "x"},
		{"intake", "--start-input", "a", "b"},
	} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}
