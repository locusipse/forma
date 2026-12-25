package cli

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// folderState is every file of a folder, git's own included, with its content.
func folderState(t *testing.T, dir string) string {
	t.Helper()
	var out bytes.Buffer
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out.WriteString(path + "\n")
		if d.Type().IsRegular() {
			out.WriteString(readFile(t, path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// No command of a consumer, and no version report, writes the other project,
// whether it is clean or holds a person's edits.
func TestProviderIsNeverWritten(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		t.Run(map[bool]string{false: "clean", true: "uncommitted and staged"}[dirty], func(t *testing.T) {
			p := newLinkPair(t)
			unwritten := func(args ...string) {
				t.Helper()
				before := folderState(t, p.shop.Dir)
				mustRun(t, args...)
				if folderState(t, p.shop.Dir) != before {
					t.Errorf("%v wrote in the other project", args)
				}
			}
			edit := func(from, to string) {
				if !dirty {
					return
				}
				p.promise(stopItem, from, to)
				gitOut(t, p.shop.Dir, "add", "-A")
				p.promise(stopItem, to, to+" again")
			}
			edit("one", "staged")
			unwritten("link", "add", "app.linked", "shop", "run")
			unwritten("link", "add", "--pin", "app.second", "shop", "run")
			unwritten("link", "list")
			unwritten("project", "version", "shop")
			p.promise(runItem, "one", "two")
			p.release("0.2.0")
			edit("staged again", "more")
			unwritten("link", "check")
			unwritten("link", "move", "app.second", "run")
			unwritten("link", "list", "--json")
			unwritten("project", "version", "shop")
		})
	}
}

// A commit that fails leaves every file and the index as they were.
func TestLinkFailedCommitRestores(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	mustRun(t, "link", "add", "app.second", "shop", "run")
	p.promise(runItem, "one", "two")
	p.release("0.2.0")
	// Another git command holds the index.
	lock := filepath.Join(p.site.Dir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	before := folderState(t, p.graph.Dir) + readFile(t, filepath.Join(p.site.Dir, ".git", "index"))
	head := p.head()
	for _, args := range [][]string{
		{"link", "add", "app.linked", "shop", "stop"},
		{"link", "check"},
	} {
		code, _, errw := run(args...)
		if code == ExitOK || !strings.Contains(errw, "commit in") {
			t.Errorf("%v: exit %d %q", args, code, errw)
		}
		if folderState(t, p.graph.Dir)+readFile(t, filepath.Join(p.site.Dir, ".git", "index")) != before || p.head() != head {
			t.Errorf("%v changed the project", args)
		}
	}
}

// An interrupt that arrives while a record is written and committed is held.
// Without that, the signal ends the test program.
func TestLinkInterruptDuringCommit(t *testing.T) {
	p := newLinkPair(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// This git interrupts its caller when it is asked to commit.
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in *\" commit \"*) kill -INT $PPID; sleep 0.2;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	if got := gitOut(t, p.site.Dir, "status", "--porcelain"); got != "" {
		t.Error(got)
	}
}

// What a command killed before its commit leaves is named.
func TestLinkUncommittedRecordIsNamed(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "app.linked", "shop", "run")
	p.promise(runItem, "one", "two")
	p.release("0.2.0")
	before := p.head()
	mustRun(t, "link", "check")
	gitOut(t, p.site.Dir, "reset", "--quiet", "--mixed", before)
	for _, args := range [][]string{{"link", "check"}, {"link", "move", "app.linked", "run"}} {
		code, _, errw := run(args...)
		if code != ExitOK || !strings.Contains(errw, p.rel(p.linked)+" holds a link and has changes that are not committed") {
			t.Errorf("%v: exit %d %q", args, code, errw)
		}
	}
}

func TestLinkOnNodesThatHoldNoneOrStaleNothing(t *testing.T) {
	p := newLinkPair(t)
	if out := mustRun(t, "link", "add", "app", "shop", "run"); !strings.Contains(out, "makes nothing stale") {
		t.Error(out)
	}
	if out := mustRun(t, "link", "add", "app.linked", "shop", "run"); strings.Contains(out, "stale") {
		t.Error(out)
	}
	product, err := filepath.Glob(filepath.Join(p.graph.Dir, "PROD-*"))
	if err != nil || len(product) != 1 {
		t.Fatal(product, err)
	}
	head := p.head()
	code, _, errw := run("link", "add", filepath.Base(product[0]), "shop", "run")
	if code == ExitOK || !strings.Contains(errw, "cannot hold a link") || strings.Contains(errw, "lint") || p.head() != head {
		t.Errorf("exit %d %q", code, errw)
	}
}
