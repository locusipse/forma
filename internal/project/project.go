package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// A Project is one project of the home.
type Project struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Version      string       `json:"project_version,omitempty"`
	Dir          string       `json:"folder"`
	Repositories []Repository `json:"repositories"`
}

// A Repository is one repository of a project. Path is where this machine has
// it: "" when none is recorded or the recorded one is gone.
type Repository struct {
	Name   string `json:"name"`
	Remote string `json:"remote,omitempty"`
	Path   string `json:"path,omitempty"`
}

// A Problem is a project folder that cannot be read.
type Problem struct {
	Dir string
	Err error // names the file
}

// A stored project is a folder and its manifest.
type stored struct {
	dir string
	manifest
}

func (s stored) has(name string) bool {
	return slices.ContainsFunc(s.Repositories, func(r manifestRepository) bool { return r.Name == name })
}

// remoteOf is the remote the manifest has for a repository, or "".
func (s stored) remoteOf(name string) string {
	for _, r := range s.Repositories {
		if r.Name == name {
			return r.Remote
		}
	}
	return ""
}

// A catalog is every project folder of the home.
type catalog struct {
	projects []stored // by folder name
	problems []Problem
}

// scan reads the project folders of the home and, with Planar, those it knows
// elsewhere. Where Planar has another folder for a project, Planar's is it.
func (h Home) scan() (catalog, error) {
	c, err := h.scanHome()
	if err != nil {
		return c, err
	}
	for _, known := range h.planarFolders() {
		i := slices.IndexFunc(c.projects, func(p stored) bool { return p.ID == known.ID })
		switch {
		case i < 0:
			c.projects = append(c.projects, known)
		case !sameFile(c.projects[i].dir, known.dir):
			h.planar.say(fmt.Sprintf("project %s has two folders: using %s, which Planar holds, not %s",
				safe(known.Name), safe(known.dir), safe(c.projects[i].dir)))
			c.projects[i] = known
		}
	}
	return c, nil
}

func (h Home) scanHome() (catalog, error) {
	var c catalog
	entries, err := os.ReadDir(h.projects())
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("list %s: %w", h.projects(), err)
	}
	for _, e := range entries {
		dir := filepath.Join(h.projects(), e.Name())
		if info, err := os.Stat(dir); strings.HasPrefix(e.Name(), ".") || err != nil || !info.IsDir() {
			continue
		}
		m, err := readManifest(dir)
		if err == nil {
			if other, ok := c.byID(m.ID); ok {
				err = fmt.Errorf("%s: the ID %s is also that of %s", filepath.Join(dir, ManifestFile), m.ID, other.dir)
			}
		}
		if err != nil {
			c.problems = append(c.problems, Problem{dir, err})
			continue
		}
		c.projects = append(c.projects, stored{dir, m})
	}
	return c, nil
}

func (c catalog) byID(id string) (stored, bool) {
	for _, p := range c.projects {
		if p.ID == id {
			return p, true
		}
	}
	return stored{}, false
}

// broken is the errors of the folders that cannot be read.
func (c catalog) broken() error {
	var errs []error
	for _, p := range c.problems {
		errs = append(errs, p.Err)
	}
	return errors.Join(errs...)
}

// get finds a project by its ID, or else by its name.
func (c catalog) get(ref string) (stored, error) {
	if p, ok := c.byID(ref); ok {
		return p, nil
	}
	var found []stored
	for _, p := range c.projects {
		if p.Name == ref {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		for _, p := range c.problems {
			if filepath.Base(p.Dir) == ref {
				return stored{}, p.Err
			}
		}
		return stored{}, fmt.Errorf("no project has the ID or name %q", ref)
	}
	return stored{}, fmt.Errorf("%d projects are named %q: give the ID", len(found), ref)
}

func (p stored) view(b bindings) Project {
	out := Project{ID: p.ID, Name: p.Name, Version: p.versionText(), Dir: p.dir, Repositories: []Repository{}}
	for _, r := range p.Repositories {
		path := b.path(p.ID, r.Name)
		if _, live := at(path); !live {
			path = ""
		}
		out.Repositories = append(out.Repositories, Repository{r.Name, r.Remote, path})
	}
	return out
}

// List returns the projects of the home, ordered by folder name, and the
// folders that cannot be read.
func (h Home) List() ([]Project, []Problem, error) {
	h.Sync()
	c, err := h.scan()
	if err != nil {
		return nil, nil, err
	}
	b, err := h.readBindings()
	if err != nil {
		return nil, nil, err
	}
	// Without git, every repository would look gone.
	if len(b.Repositories) > 0 {
		if _, err := exec.LookPath("git"); err != nil {
			return nil, nil, fmt.Errorf("git cannot be run: %w", err)
		}
	}
	out := []Project{}
	for _, p := range c.projects {
		out = append(out, p.view(b))
	}
	return out, c.problems, nil
}

// Get returns the project with the ID or name ref.
func (h Home) Get(ref string) (Project, error) {
	h.Sync()
	c, err := h.scan()
	if err != nil {
		return Project{}, err
	}
	p, err := c.get(ref)
	if err != nil {
		return Project{}, err
	}
	b, err := h.readBindings()
	if err != nil {
		return Project{}, err
	}
	return p.view(b), nil
}

// folderOf returns the project folder of the home that dir is in, or is. dir
// has its links resolved.
func (h Home) folderOf(dir string) (string, bool) {
	root := h.projects()
	for child, parent := dir, filepath.Dir(dir); parent != child; child, parent = parent, filepath.Dir(parent) {
		if sameFile(parent, root) && !strings.HasPrefix(filepath.Base(child), ".") {
			return child, true
		}
	}
	for _, p := range h.planarFolders() {
		if within(p.dir, dir) {
			return p.dir, true
		}
	}
	// A project folder may be a link to a folder elsewhere.
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		folder := filepath.Join(root, e.Name())
		for d := dir; ; d = filepath.Dir(d) {
			if sameFile(d, folder) {
				return folder, true
			}
			if d == filepath.Dir(d) {
				break
			}
		}
	}
	return "", false
}

// Find returns the project that claims the directory: the one whose folder it
// is in, else the one Planar names for the repository the directory is in,
// else the one whose repository is recorded here, else the only one
// whose manifest has the remote of its origin. ok is false when none claims
// it. A match by remote records the repository's path when no live path is
// recorded for that name; nothing else is written. Outside a project folder
// and any repository the error is ErrNoRepository.
func (h Home) Find(dir string) (p Project, ok bool, err error) {
	resolved, err := resolve(dir)
	if err != nil {
		return Project{}, false, err
	}
	h.Sync()
	c, err := h.scan()
	if err != nil {
		return Project{}, false, err
	}
	b, err := h.readBindings()
	if err != nil {
		return Project{}, false, err
	}
	if folder, in := h.folderOf(resolved); in {
		for _, s := range c.projects {
			if sameFile(s.dir, folder) {
				return s.view(b), true, nil
			}
		}
		for _, problem := range c.problems {
			if sameFile(problem.Dir, folder) {
				return Project{}, false, problem.Err
			}
		}
	}
	// Asking also lets Planar correct the path of a repository that moved.
	id, holder, held, named := h.which(resolved)
	repo, err := locate(resolved)
	outside := errors.Is(err, ErrNoRepository)
	if s, ok := c.byID(id); named && ok {
		// Planar answers by containment: a submodule or clone nested in a
		// repository it knows is not that repository.
		r, live := at(held.Path)
		if outside || err == nil && live && r.is(repo) {
			if live && s.has(held.Name) && !samePath(b.path(s.ID, held.Name), held.Path) {
				if b, err = h.record(s.ID, held.Name, held.Path); err != nil {
					return Project{}, false, err
				}
			}
			return s.view(b), true, nil
		}
	}
	if err != nil {
		return Project{}, false, err
	}
	s, name, err := claim(c, b, repo)
	if err == nil && s == nil && named {
		// Planar has this repository for a project that Forma cannot read.
		if r, live := at(held.Path); live && r.is(repo) {
			err = &HeldError{Project: Project{ID: id, Name: holder}, Path: repo.root, ByPlanar: true}
		}
	}
	if err != nil || s == nil {
		return Project{}, false, err
	}
	if name != "" { // claimed by remote, and the path is to be recorded
		unlock, err := h.lock()
		if err != nil {
			return Project{}, false, err
		}
		defer unlock()
		if c, err = h.scan(); err != nil {
			return Project{}, false, err
		}
		if b, err = h.readBindings(); err != nil {
			return Project{}, false, err
		}
		if s, name, err = claim(c, b, repo); err != nil || s == nil {
			return Project{}, false, err
		}
		if name != "" {
			paths := pathsOf(*s, b)
			paths[name] = repo.root
			if err := h.claim(*s, paths, repo.root); err != nil {
				return Project{}, false, err
			}
			b.set(s.ID, name, repo.root)
			if err := h.writeBindings(b); err != nil {
				return Project{}, false, err
			}
		}
	}
	return s.view(b), true, nil
}

// claim is the project that claims a repository, or nil. record is the name to
// record the repository's path under, or "".
func claim(c catalog, b bindings, repo repository) (s *stored, record string, err error) {
	holders, err := pathHolders(c, b, repo)
	if err != nil {
		return nil, "", err
	}
	if len(holders) > 0 {
		for _, h := range holders[1:] {
			if h.project.ID != holders[0].project.ID {
				return nil, "", fmt.Errorf("%s is recorded for two projects, %s and %s", repo.root, holders[0].project.Name, h.project.Name)
			}
		}
		return &holders[0].project, "", nil
	}
	matches := remoteHolders(c, remoteKey(repo.remote()))
	if len(matches) == 0 {
		return nil, "", nil
	}
	for _, m := range matches[1:] {
		if m.project.ID != matches[0].project.ID {
			return nil, "", nil
		}
	}
	for _, m := range matches {
		if _, live := at(b.path(m.project.ID, m.name)); !live {
			return &m.project, m.name, nil
		}
	}
	return &matches[0].project, "", nil
}

// A holder is a project that has a repository, and the name it has it under.
type holder struct {
	project stored
	name    string
}

// pathHolders is the projects whose recorded path of a repository is repo. A
// path recorded for a project that is gone holds nothing; for one that may be
// among the folders that cannot be read, it is an error.
func pathHolders(c catalog, b bindings, repo repository) ([]holder, error) {
	var out []holder
	for _, r := range b.Repositories {
		other, live := at(r.Path)
		if !live || !other.is(repo) {
			continue
		}
		p, ok := c.byID(r.Project)
		switch {
		case ok && p.has(r.Name):
			out = append(out, holder{p, r.Name})
		case !ok && len(c.problems) > 0:
			return nil, fmt.Errorf("%s is recorded for %s, which may be a project that cannot be read: %w", repo.root, r.Project, c.broken())
		}
	}
	return out, nil
}

// remoteHolders is the repositories in any manifest with the remote key.
func remoteHolders(c catalog, key string) []holder {
	var out []holder
	if key == "" {
		return nil
	}
	for _, p := range c.projects {
		for _, r := range p.Repositories {
			if remoteKey(r.Remote) == key {
				out = append(out, holder{p, r.Name})
			}
		}
	}
	return out
}
