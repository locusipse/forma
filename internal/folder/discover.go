// Package folder reads a folder of repositories: which there are, what their
// build files state and which require which, and checks a plan of projects
// made from them.
//
// A repository is only read, at its HEAD, through git. Nothing of it is run
// and nothing of it is written.
package folder

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// The bounds of a search.
const (
	maxDepth   = 4     // how many folders below the one given a repository may be
	maxFolders = 20000 // how many folders are looked into
)

// vendored are the folders that hold code of others, or build output.
var vendored = []string{"vendor", "node_modules", "third_party", "build", "dist", "target", "testdata"}

// Found is what a search of a folder gave.
type Found struct {
	Repositories []string // folders, relative to the one searched
	Skipped      []string // what was not looked at, and why
}

// Find searches folder, which has its links resolved, for Git repositories.
// One inside another is not taken, and is named as skipped. No symbolic link
// is followed.
func Find(ctx context.Context, folder string) (Found, error) {
	var out Found
	skipped := map[string][]string{}
	seen := 0
	var walk func(rel string, depth int) error
	walk = func(rel string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if seen++; seen > maxFolders {
			return errStop
		}
		entries, err := os.ReadDir(filepath.Join(folder, rel))
		if err != nil {
			if rel == "" {
				return err
			}
			skipped["could not be read"] = append(skipped["could not be read"], rel)
			return nil
		}
		for _, e := range entries {
			sub := filepath.ToSlash(filepath.Join(rel, e.Name()))
			dir := filepath.Join(folder, sub)
			note := func(why string) { skipped[why] = append(skipped[why], sub) }
			switch {
			case e.Type()&fs.ModeSymlink != 0:
				if info, err := os.Stat(dir); err == nil && info.IsDir() {
					note("symbolic links, which are not followed")
				}
			case !e.IsDir():
			case e.Name() == ".git":
			case strings.HasPrefix(e.Name(), "."):
				note("hidden folders")
			case slices.Contains(vendored, e.Name()):
				note("vendored or build folders")
			case !plain(sub):
				note("names that are too long, or hold a control character or spaces other than single ones")
			default:
				switch kind := classify(ctx, dir); kind {
				case repository:
					out.Repositories = append(out.Repositories, sub)
				case folderOnly:
					if depth == maxDepth {
						note(fmt.Sprintf("folders %d levels down, past which nothing is looked for", maxDepth))
					} else if err := walk(sub, depth+1); err != nil {
						return err
					}
				default:
					note(kind)
				}
			}
		}
		return nil
	}
	err := walk("", 1)
	if errors.Is(err, errStop) {
		out.Skipped = append(out.Skipped, fmt.Sprintf("the search stopped after %d folders: what is past them was not looked at", maxFolders))
	} else if err != nil {
		return out, err
	}
	sort.Strings(out.Repositories)
	if nested(ctx, folder, out.Repositories, skipped) {
		out.Skipped = append(out.Skipped, fmt.Sprintf("the search inside repositories stopped after %d folders: a repository past them is not named", maxFolders))
	}
	out.Skipped = append(out.Skipped, sayAll(skipped)...)
	return out, nil
}

var errStop = errors.New("stop")

// mostNearby bounds the folders that Nearby looks into.
const mostNearby = 1000

// Nearby names up to most repositories one or two folders below folder, and
// reports whether it saw more. It runs no git and takes a short time whatever
// the folder holds: a repository is a folder with a .git folder, and what is
// hidden, vendored or past the bound is not looked at.
func Nearby(folder string, most int) (names []string, more bool) {
	looked := 0
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		entries, err := os.ReadDir(filepath.Join(folder, rel))
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			sub := filepath.ToSlash(filepath.Join(rel, name))
			if more || looked >= mostNearby {
				return
			}
			if !e.IsDir() || strings.HasPrefix(name, ".") || slices.Contains(vendored, name) || !plain(sub) {
				continue
			}
			looked++
			info, err := os.Lstat(filepath.Join(folder, sub, ".git"))
			switch {
			case err == nil && info.IsDir() && len(names) == most:
				more = true
			case err == nil && info.IsDir():
				names = append(names, sub)
			case err != nil && depth == 1:
				walk(sub, 2)
			}
		}
	}
	walk("", 1)
	return names, more
}

// nested names the repositories of their own that are inside the ones found,
// as deep as the search goes. It has its own bound, so that large working
// trees take nothing from the search, and reports whether it reached it.
func nested(ctx context.Context, folder string, repos []string, skipped map[string][]string) (cut bool) {
	seen := 0
	var walk func(repo, rel string)
	walk = func(repo, rel string) {
		if strings.Count(rel, "/")+1 >= maxDepth || cut || ctx.Err() != nil {
			return
		}
		if seen++; seen > maxFolders {
			cut = true
			return
		}
		entries, err := os.ReadDir(filepath.Join(folder, rel))
		if err != nil {
			skipped["could not be read"] = append(skipped["could not be read"], rel)
			return
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") || slices.Contains(vendored, name) {
				continue
			}
			sub := rel + "/" + name
			dir := filepath.Join(folder, sub)
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
				walk(repo, sub)
			} else if classify(ctx, dir) == repository && !submodule(ctx, filepath.Join(folder, repo), strings.TrimPrefix(sub, repo+"/")) {
				const why = "repositories inside another repository"
				skipped[why] = append(skipped[why], sub)
			}
		}
	}
	for _, r := range repos {
		walk(r, r)
	}
	return cut
}

// submodule reports whether the index of the repository holds path as one.
func submodule(ctx context.Context, repo, path string) bool {
	out, err := gitRead(ctx, repo, nil, "--literal-pathspecs", "ls-files", "--stage", "--", path)
	return err == nil && strings.HasPrefix(string(out), "160000 ")
}

// shownSkipped is how many folders of one kind are named.
const shownSkipped = 5

func sayAll(skipped map[string][]string) []string {
	var whys []string
	for why := range skipped {
		whys = append(whys, why)
	}
	sort.Strings(whys)
	var out []string
	for _, why := range whys {
		names := skipped[why]
		var shown []string
		for _, n := range names[:min(len(names), shownSkipped)] {
			shown = append(shown, quoted(n))
		}
		line := fmt.Sprintf("skipped, %s: %s", why, strings.Join(shown, ", "))
		if n := len(names) - shownSkipped; n > 0 {
			line += fmt.Sprintf(" and %d more", n)
		}
		out = append(out, line)
	}
	return out
}

// What a folder is.
const (
	folderOnly = "folder"
	repository = "repository"
)

// classify says what dir is: a repository of its own, a folder to search, or
// why it is neither.
func classify(ctx context.Context, dir string) string {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	switch {
	case err != nil:
		if isBare(dir) {
			return "bare repositories"
		}
		return folderOnly
	case info.IsDir():
		if _, err := gitRead(ctx, dir, nil, "rev-parse", "--git-dir"); err != nil {
			return "folders with a .git that git does not take"
		}
		return repository
	}
	// A .git file: a worktree, a submodule, or a repository whose Git folder
	// is elsewhere.
	out, err := gitRead(ctx, dir, nil, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return "folders with a .git that git does not take"
	}
	gitDir, common, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	switch {
	case gitDir != common:
		return "worktrees of a repository"
	case strings.Contains(filepath.ToSlash(common), "/.git/modules/"):
		return "submodules"
	}
	return repository
}

func isBare(dir string) bool {
	for _, p := range []string{"HEAD", "objects", "refs"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			return false
		}
	}
	return true
}
