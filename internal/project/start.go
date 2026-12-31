package project

// What is asked of a folder before a project is made of it. Nothing here
// writes.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// How long the name of a project of a folder may be, and how many folders are
// looked into for a repository.
const (
	maxStartName = 100
	maxFolders   = 20000
)

// A Place is a folder that a project is to be made of.
type Place struct {
	// Folder has its links resolved and each name as the disk spells it.
	Folder string
	// Repository is the root of the repository's main working tree, or "" when
	// the folder is in none.
	Repository string
}

// Root is what the project is made of: the repository, else the folder.
func (p Place) Root() string {
	if p.Repository != "" {
		return p.Repository
	}
	return p.Folder
}

// PlaceOf says what dir is, and refuses what no project is made of: a folder
// inside a repository that is not its root, one in Forma's home or that holds
// it, and, where there is no repository, one that no repository is made in.
// userHome is the person's home folder.
func (h Home) PlaceOf(ctx context.Context, dir, userHome string) (Place, error) {
	resolved, err := resolve(dir)
	if err != nil {
		return Place{}, err
	}
	p := Place{Folder: Canonical(resolved)}
	if _, err := ReadGit(ctx, p.Folder, nil, "rev-parse", "--git-dir"); err == nil {
		if p.Repository, err = rootOf(ctx, p.Folder); err != nil {
			return p, err
		}
	}
	home := realPath(h.Dir)
	held := "this folder"
	if p.Repository != "" {
		held = "this folder's repository"
	}
	switch {
	case within(p.Root(), home):
		return p, fmt.Errorf("%s holds Forma's home %s, and no project is made of one that does: "+
			"run this in another folder, or set %s outside; nothing was made", held, ShellWord(home), HomeVariable)
	case within(home, p.Folder):
		return p, fmt.Errorf("this folder is inside Forma's home %s: run this in a folder of its own; nothing was made", ShellWord(home))
	}
	if p.Repository == "" {
		return p, h.MayInit(ctx, p.Folder, userHome)
	}
	return p, nil
}

// AtTop reports whether folder is the top of a working tree.
func AtTop(folder string) bool {
	top, err := ReadGit(context.Background(), folder, nil, "rev-parse", "--show-toplevel")
	return err == nil && sameFile(strings.TrimRight(string(top), "\r\n"), folder)
}

// rootOf is the root of the repository whose top folder is. A linked worktree
// belongs to its main repository.
func rootOf(ctx context.Context, folder string) (string, error) {
	top, err := ReadGit(ctx, folder, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", errors.New("this folder is in a Git folder or a bare repository, which has no files to work in; nothing was made")
	}
	if t := strings.TrimRight(string(top), "\r\n"); !sameFile(t, folder) {
		return "", fmt.Errorf("this folder is inside the repository %s: run this there, or in a folder of its own; nothing was made", ShellWord(t))
	}
	r, err := locate(folder)
	return r.root, err
}

// MayInit refuses the folders, in no repository, that none is made in.
func (h Home) MayInit(ctx context.Context, folder, userHome string) error {
	refuse := func(why string) error {
		return fmt.Errorf("%s: no Git repository is made here; nothing was made. Run this in a folder of its own, or run 'git init' here first", why)
	}
	if filepath.Dir(folder) == folder {
		return refuse("this is the root of the file system")
	}
	if within(folder, realPath(userHome)) {
		return refuse("this is, or holds, your home folder")
	}
	// git reads no repository here: one that is there is one it cannot read.
	for dir := folder; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, fs.ErrNotExist) || bare(dir) {
			said := "git does not take it"
			if _, err := ReadGit(ctx, folder, nil, "rev-parse", "--git-dir"); err != nil {
				said = err.Error()
			}
			return fmt.Errorf("there is a repository at %s that git cannot read (%s); nothing was made", ShellWord(dir), said)
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	held, err := holds(ctx, folder)
	if err != nil {
		return err
	}
	if held != "" {
		return refuse("this folder holds repositories (" + ShellWord(held) + " is one)")
	}
	return nil
}

// bare reports whether dir looks like a repository with no working tree.
func bare(dir string) bool {
	for name, folder := range map[string]bool{"HEAD": false, "objects": true, "refs": true} {
		if st, err := os.Stat(filepath.Join(dir, name)); err != nil || st.IsDir() != folder {
			return false
		}
	}
	return true
}

// holds is a repository somewhere under folder, or "". Every folder is looked
// into, also hidden and build folders; no link is followed.
func holds(ctx context.Context, folder string) (string, error) {
	var found string
	seen := 0
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case path == folder:
			return err
		case err != nil:
			return nil // what cannot be read is passed by
		case d.Name() == ".git" || d.IsDir() && bare(path):
			if found = filepath.Dir(path); d.Name() != ".git" {
				found = path
			}
			return fs.SkipAll
		case d.IsDir():
			if seen++; seen > maxFolders {
				return fmt.Errorf("this folder holds more than %d folders, too many to look through for repositories; "+
					"nothing was made. Run 'git init' here first", maxFolders)
			}
		}
		return nil
	})
	if rel, relErr := filepath.Rel(folder, found); found != "" && relErr == nil {
		found = rel
	}
	return found, err
}

// Canonical is path with each name as its folder lists it: a file system that
// does not tell letter case, or the forms of a letter, apart takes others. A
// folder spelled two ways is one folder, and has one record.
func Canonical(path string) string {
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	parent = Canonical(parent)
	given := filepath.Join(parent, filepath.Base(path))
	entries, err := os.ReadDir(parent)
	if err != nil {
		return given
	}
	for _, e := range entries {
		if e.Name() == filepath.Base(path) {
			return given
		}
	}
	// Another spelling: the entry that is the same file.
	for _, e := range entries {
		if at := filepath.Join(parent, e.Name()); e.Type()&fs.ModeSymlink == 0 && sameFile(at, given) {
			return at
		}
	}
	return given
}

var notOfName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// RepositoryName is a folder's name, made one that a repository may have.
func RepositoryName(folder string) string {
	name := strings.TrimLeft(notOfName.ReplaceAllString(folder, "-"), ".-")
	if name == "" {
		return "repository"
	}
	return name
}

// CheckNewName refuses a name no new project of this home can have.
func (h Home) CheckNewName(name string) error {
	const another = "; give another with --name; nothing was made"
	if checkName("project", name) != nil || len(name) > maxStartName {
		return fmt.Errorf("%q is no name for a project: a name is at most %d letters, digits, dots, dashes and underscores, "+
			"and does not start with a dot or a dash%s", name, maxStartName, another)
	}
	c, err := h.scan()
	if err != nil {
		return err
	}
	// A file system may not tell names apart by case.
	for _, p := range c.projects {
		if strings.EqualFold(p.Name, name) {
			return fmt.Errorf("a project named %s exists%s", p.Name, another)
		}
	}
	target := filepath.Join(h.projects(), name)
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the folder %s exists and is no project%s", ShellWord(target), another)
	}
	return nil
}

// CanCommitProjects fails when git has no identity to commit with where
// projects are kept: one may be set for some places only.
func (h Home) CanCommitProjects() error {
	err := checkIdentity(string(filepath.Separator))
	if err == nil {
		return nil
	}
	for dir := realPath(h.projects()); filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		if _, statErr := os.Stat(dir); statErr != nil {
			continue
		}
		// git takes a Git folder that is not there, in a folder that is.
		there := "--git-dir=" + filepath.Join(dir, "forma-identity.git")
		for _, v := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
			if _, e := quietGit(string(filepath.Separator), there, "var", v); e != nil {
				return fmt.Errorf("%w\nIt is needed in Forma's projects folder, %s", err, h.projects())
			}
		}
		return nil
	}
	return err
}

// Init makes an empty Git repository in a folder.
func Init(folder string) error {
	_, err := git(folder, "init", "--quiet")
	return err
}
