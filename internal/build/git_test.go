package build

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/store"
)

// Records reads a history with a few git processes. The functions below read it
// the plain way, a few processes for each commit of a unit, and both must say
// the same of the same history.

func (r Repo) plainDiff(from, to string) (map[string]string, []string, error) {
	out, err := r.git("diff-tree", "-r", "-z", "--no-renames", from, to)
	if err != nil {
		return nil, nil, err
	}
	parts := strings.Split(out, "\x00")
	how, names := map[string]string{}, []string{}
	for i := 0; i+1 < len(parts); i += 2 {
		if fields := strings.Fields(parts[i]); len(fields) == 5 {
			how[parts[i+1]] = fields[4]
			names = append(names, parts[i+1])
		}
	}
	return how, names, nil
}

func (r Repo) plainParent(commit string) (string, error) {
	out, err := r.git("rev-list", "--parents", "-n", "1", commit, "--")
	if err != nil {
		return "", err
	}
	if fields := strings.Fields(out); len(fields) > 1 {
		return fields[1], nil
	}
	return r.git("hash-object", "-t", "tree", "--stdin")
}

func (r Repo) plainWrote(commits []string, tip string) (files, undone []string, err error) {
	seen := map[string]bool{}
	for i, commit := range commits {
		parent, err := r.plainParent(commit)
		if err != nil {
			return nil, nil, err
		}
		made, names, err := r.plainDiff(parent, commit)
		if err != nil {
			return nil, nil, err
		}
		since, _, err := r.plainDiff(commit, tip)
		if err != nil {
			return nil, nil, err
		}
		before, _, err := r.plainDiff(parent, tip)
		if err != nil {
			return nil, nil, err
		}
		var atLatest, beforeAtLatest map[string]string
		if i > 0 {
			if atLatest, _, err = r.plainDiff(commit, commits[0]); err != nil {
				return nil, nil, err
			}
			if beforeAtLatest, _, err = r.plainDiff(parent, commits[0]); err != nil {
				return nil, nil, err
			}
		}
		for _, path := range names {
			if seen[path] {
				continue
			}
			seen[path] = true
			files = append(files, path)
			if made[path] == "D" || i > 0 && (atLatest[path] == "D" || beforeAtLatest[path] == "") {
				continue
			}
			if how, ok := since[path]; ok && (how == "D" || before[path] == "") {
				undone = append(undone, path)
			}
		}
	}
	return files, undone, nil
}

func (r Repo) plainRecords(tip string) (map[string]Built, error) {
	out, err := r.git("log", "--no-show-signature", "--grep=^"+unitTrailer, "--format=%x1e%H %T%n%B", tip, "--")
	if err != nil {
		return nil, err
	}
	records := map[string]Built{}
	for _, entry := range strings.Split(out, "\x1e") {
		lines := strings.Split(entry, "\n")
		commit, tree, _ := strings.Cut(lines[0], " ")
		b, unit, built := NoBuild(), "", ""
		b.Commit = commit
		for _, l := range lines[1:] {
			if v, ok := strings.CutPrefix(l, unitTrailer); ok {
				unit = v
			} else if v, ok := strings.CutPrefix(l, keyTrailer); ok {
				b.Key = v
			} else if v, ok := strings.CutPrefix(l, treeTrailer); ok {
				built = v
			} else if v, ok := strings.CutPrefix(l, readTrailer); ok {
				if name, err := strconv.Unquote(v); err == nil {
					b.Read = append(b.Read, name)
				}
			} else if v, ok := strings.CutPrefix(l, evalTrailer); ok {
				id, status, _ := strings.Cut(v, " ")
				if status == store.StatusPass || status == store.StatusSkip {
					b.Results = append(b.Results, store.Result{ID: id, Status: status})
				}
			}
		}
		b.Amended = built != tree
		if latest, newer := records[unit]; newer {
			latest.earlier = append(latest.earlier, b.Commit)
			records[unit] = latest
		} else if unit != "" {
			records[unit] = b
		}
	}
	for unit, b := range records {
		files, undone, err := r.plainWrote(append([]string{b.Commit}, b.earlier...), tip)
		if err != nil {
			return nil, err
		}
		b.Files, b.Undone = append(b.Files, files...), append(b.Undone, undone...)
		records[unit] = b
	}
	return records, nil
}

// A history is a repository that random commits are made in: builds of a few
// units, and a person who changes, removes, puts back, amends, reverts and
// merges. Its paths are few, so that commits meet on them, and hold names and
// kinds that git treats apart.
type history struct {
	t    *testing.T
	dir  string
	rand *rand.Rand
}

func (h history) git(args ...string) string {
	h.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", h.dir, "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		h.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// change writes, removes or remakes a few paths.
func (h history) change() {
	h.t.Helper()
	// "d" is a file at times and a folder at others.
	paths := []string{"a", "b", "c", "with space", "quo\"ted", "new\nline", "é", ":colon", "d", "d/e", "link", "run"}
	for range h.rand.IntN(4) {
		path := paths[h.rand.IntN(len(paths))]
		file := filepath.Join(h.dir, path)
		what := h.rand.IntN(8)
		if info, err := os.Lstat(file); err == nil && (what < 3 || info.IsDir()) {
			if err := os.RemoveAll(file); err != nil {
				h.t.Fatal(err)
			}
			continue
		}
		if parent := filepath.Dir(file); parent != h.dir {
			if info, err := os.Lstat(parent); err == nil && !info.IsDir() {
				os.Remove(parent)
			}
			if err := os.MkdirAll(parent, 0o755); err != nil {
				h.t.Fatal(err)
			}
		}
		content := []byte(strconv.Itoa(h.rand.IntN(3))) // few, so that a file is often as it was
		os.Remove(file)
		var err error
		switch what {
		case 3:
			err = os.Symlink(string(content), file)
		case 4:
			err = os.WriteFile(file, content, 0o755)
		default:
			err = os.WriteFile(file, content, 0o644)
		}
		if err != nil {
			h.t.Fatal(err)
		}
	}
	h.git("add", "-A")
}

func (h history) message() string {
	unit := "U" + strconv.Itoa(h.rand.IntN(5))
	tree := h.git("write-tree")
	if h.rand.IntN(8) == 0 {
		tree = "amended"
	}
	return "Build: " + unit + "\n\n" + unitTrailer + unit + "\n" + keyTrailer + "k" + strconv.Itoa(h.rand.IntN(3)) + "\n" +
		treeTrailer + tree + "\n" + evalTrailer + unit + ":invariant:1 pass\n" + readTrailer + strconv.Quote("a") + "\n"
}

func (h history) commit(message string) {
	h.git("commit", "-q", "--allow-empty", "--cleanup=verbatim", "-m", message)
}

func TestRecordsSaysWhatReadingOneCommitAtATimeSays(t *testing.T) {
	for seed := range uint64(3) {
		h := history{t, t.TempDir(), rand.New(rand.NewPCG(seed, 274))}
		h.git("init", "-q", "-b", "main")
		// The first commit, which has no parent, is a unit's in half of them.
		h.change()
		if seed%2 == 0 {
			h.commit(h.message())
		} else {
			h.commit("start")
		}
		for range 50 {
			switch what := h.rand.IntN(20); {
			case what < 8:
				h.change()
				h.commit(h.message())
			case what < 13:
				h.change()
				h.commit("a person")
			case what == 13:
				h.change()
				h.git("commit", "-q", "--amend", "--allow-empty", "--no-edit")
			case what == 14 && h.git("rev-list", "--count", "HEAD") != "1":
				if h.git("rev-list", "--merges", "-n", "1", "HEAD~1..HEAD") == "" {
					h.git("revert", "--no-commit", "HEAD")
					h.commit("revert")
				}
			case what == 15:
				// A build on a branch of its own, merged, at times as a unit's
				// commit itself.
				h.git("checkout", "-q", "-b", "side")
				h.change()
				h.commit(h.message())
				h.git("checkout", "-q", "main")
				h.change()
				h.commit("a person")
				h.git("merge", "-q", "--no-ff", "--no-commit", "-s", "ours", "side")
				message := "merge"
				if h.rand.IntN(2) == 0 {
					message = h.message()
				}
				h.commit(message)
				h.git("branch", "-q", "-D", "side")
			}
		}
		repo := Repo{Dir: h.dir}
		tips := strings.Fields(h.git("rev-list", "HEAD"))
		built, undone, again := 0, 0, 0
		for i := 0; i < len(tips); i += 13 {
			want, err := repo.plainRecords(tips[i])
			if err != nil {
				t.Fatal(err)
			}
			got, err := repo.Records(tips[i])
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, tip %s:\n%+v\nwant\n%+v", seed, tips[i], got, want)
			}
			for _, b := range want {
				built += len(b.Files)
				undone += len(b.Undone)
				again += len(b.earlier)
			}
		}
		if built == 0 || undone == 0 || again == 0 {
			t.Errorf("seed %d compares too little: %d files, %d undone, %d builds before", seed, built, undone, again)
		}
	}
}
