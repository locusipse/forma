package build

// What a builder and a judge see of a worktree, and what a builder writes there.
// Neither touches the worktree itself: a model answers which files to open and
// what to write, and forma does it, inside the worktree and nowhere else.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The most a turn is given of a worktree, in bytes.
const (
	maxListing = 12000 // of the names of its files
	maxFile    = 40000 // of one file: a larger one is not given, and not written over
	maxOpened  = 60000 // of all the files of a turn
	maxWrite   = 200000
	maxWrites  = 50
)

// A File is one file as a turn is given it: its content, or why there is none.
type File struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Missing string `json:"missing,omitempty"`
}

// A View is a worktree as a turn is given it.
type View struct {
	Files   []string `json:"files"`
	LeftOut int      `json:"files_left_out"`
	Changed []string `json:"changed"` // against the commit that is checked out
	Opened  []File   `json:"opened"`
}

// View lists the files of a worktree, those under first before the others, and
// opens the changed ones and those asked for. A file that hidden reports, which
// may be nil, is not opened.
func (r Repo) View(w Worktree, first string, open []string, hidden func(string) bool) (View, error) {
	tree, changed, err := r.Snapshot(w.Path, w.Head)
	if err != nil {
		return View{}, err
	}
	out, err := r.git("ls-tree", "-r", "-z", "--name-only", tree)
	if err != nil {
		return View{}, err
	}
	var all []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			all = append(all, name)
		}
	}
	under := func(name string) bool { return first == "" || Within(name, first) }
	slices.SortStableFunc(all, func(a, b string) int {
		switch {
		case under(a) == under(b):
			return 0
		case under(a):
			return -1
		}
		return 1
	})
	v := View{Files: []string{}, Changed: changed, Opened: []File{}}
	size := 0
	for i, name := range all {
		if size += len(name) + 3; size > maxListing {
			v.LeftOut = len(all) - i
			break
		}
		v.Files = append(v.Files, name)
	}
	root, err := os.OpenRoot(w.Path)
	if err != nil {
		return View{}, err
	}
	defer root.Close()
	seen, size := map[string]bool{}, 0
	for _, name := range slices.Concat(open, changed) {
		if seen[name] {
			continue
		}
		seen[name] = true
		f := File{Path: name}
		if !slices.Contains(all, name) {
			f.Missing = "there is no such file"
		} else if hidden != nil && hidden(name) {
			f.Missing = "it is part of a unit this one requires: use what that unit exposes"
		} else if info, err := root.Lstat(name); err != nil || !info.Mode().IsRegular() {
			f.Missing = "it is no regular file"
		} else if info.Size() > maxFile {
			f.Missing = "it is too large to be given: leave it as it is"
		} else if size+int(info.Size()) > maxOpened {
			f.Missing = "no room for it in this turn"
		} else if b, err := root.ReadFile(name); err != nil {
			return View{}, err
		} else if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			f.Missing = "it is not text"
		} else {
			f.Content, size = string(b), size+len(b)
		}
		v.Opened = append(v.Opened, f)
	}
	return v, nil
}

// A Write is one file a builder writes.
type Write struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// writable says why a name may not be written, or "".
func writable(root *os.Root, name string) string {
	if !filepath.IsLocal(name) || path.Clean(name) != name || name == "." || strings.Contains(name, `\`) ||
		strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "it is not a plain path inside the repository"
	}
	parts := strings.Split(name, "/")
	// The names git itself answers to.
	for _, part := range parts {
		if plain := strings.TrimRight(part, ". "); strings.EqualFold(plain, ".git") || strings.EqualFold(plain, "git~1") {
			return "git's own files are not written"
		}
	}
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return ""
		case err != nil:
			return "it cannot be read"
		case info.Mode()&fs.ModeSymlink != 0:
			return "it goes through a link"
		case i < len(parts)-1 && !info.IsDir():
			return "a file is where a folder would be"
		case i == len(parts)-1 && !info.Mode().IsRegular():
			return "it is no regular file"
		case i == len(parts)-1 && info.Size() > maxFile:
			return "it is too large to have been given, so it is not written over"
		}
	}
	return ""
}

// Apply writes and removes files in a worktree, and says what it did not do.
// The same call again gives the same files.
func (r Repo) Apply(w Worktree, writes []Write, deletes []string) (refused []string, err error) {
	root, err := os.OpenRoot(w.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	refused = []string{}
	refuse := func(name, why string) { refused = append(refused, fmt.Sprintf("%q was not written: %s", name, why)) }
	var written []string
	for i, f := range writes {
		switch why := writable(root, f.Path); {
		case i >= maxWrites:
			refuse(f.Path, fmt.Sprintf("a turn writes at most %d files", maxWrites))
		case why != "":
			refuse(f.Path, why)
		case len(f.Content) > maxWrite:
			refuse(f.Path, "it is too large")
		default:
			if err := root.MkdirAll(path.Dir(f.Path), 0o755); err != nil {
				return nil, err
			}
			if err := root.WriteFile(f.Path, []byte(f.Content), 0o644); err != nil {
				return nil, err
			}
			written = append(written, f.Path)
		}
	}
	for _, name := range deletes {
		if why := writable(root, name); why != "" {
			refuse(name, why)
		} else if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	// What the repository ignores is never committed, so the builder is told.
	if len(written) > 0 {
		common, err := r.git("rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return nil, err
		}
		for _, name := range written {
			_, code, err := r.command(w.Path, nil, "--git-dir="+common, "--work-tree="+w.Path, "check-ignore", "-q", "--no-index", "--", name)
			if code == 0 {
				refused = append(refused, fmt.Sprintf("%q is ignored by the repository, so it is not committed", name))
			} else if code != 1 {
				return nil, err
			}
		}
	}
	return refused, nil
}
