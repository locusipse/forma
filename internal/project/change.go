package project

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
)

// A HeldError refuses a repository that another project holds.
type HeldError struct {
	Project  Project
	Name     string // the repository's name there, unless ByPlanar
	Path     string // the folder that was to be added
	ByPlanar bool   // Planar holds it for the project, which has an ID and a name only
}

func (e *HeldError) Error() string {
	if e.ByPlanar {
		id := safe(e.Project.ID)
		return fmt.Sprintf("%s already belongs to project %s (%s), which Planar holds: a repository is in one project (planar project forget %s drops a project that is gone)",
			safe(e.Path), safe(cmp.Or(e.Project.Name, e.Project.ID)), id, id)
	}
	return fmt.Sprintf("%s already belongs to project %s (%s), as %s: a repository is in one project",
		e.Path, e.Project.Name, e.Project.ID, e.Name)
}

// repositoryToAdd finds the repository of dir and refuses what is Forma's own.
func (h Home) repositoryToAdd(dir string) (repository, error) {
	resolved, err := resolve(dir)
	if err != nil {
		return repository{}, err
	}
	if folder, in := h.folderOf(resolved); in {
		return repository{}, fmt.Errorf("%s is in the project folder %s, which is not a code repository", resolved, folder)
	}
	repo, err := locate(resolved)
	if err != nil {
		return repository{}, err
	}
	// Writing a home that is inside the repository would change it.
	if home := realPath(h.Dir); within(repo.root, home) {
		return repository{}, fmt.Errorf("Forma's home %s is inside the repository %s: set %s to a folder outside it", h.Dir, repo.root, HomeVariable)
	}
	return repo, nil
}

// realPath resolves the links of the part of an absolute path that exists.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(realPath(parent), filepath.Base(path))
}

// within reports whether path is dir or is under it.
func within(dir, path string) bool {
	for {
		if sameFile(dir, path) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// Create makes a project from the repository dir is in. name is the project's
// and as the repository's; each defaults to the repository's folder name. The
// project folder is made complete, with one commit, or not at all.
func (h Home) Create(dir, name, as string) (Project, error) {
	h.Sync() // first: it says where project folders are
	repo, err := h.repositoryToAdd(dir)
	if err != nil {
		return Project{}, err
	}
	if name == "" {
		name = repo.name()
	}
	if as == "" {
		as = repo.name()
	}
	if err := checkName("project", name); err != nil {
		return Project{}, err
	}
	if err := checkName("repository", as); err != nil {
		return Project{}, err
	}
	unlock, err := h.lock()
	if err != nil {
		return Project{}, err
	}
	defer unlock()
	c, err := h.scan()
	if err != nil {
		return Project{}, err
	}
	b, err := h.readBindings()
	if err != nil {
		return Project{}, err
	}
	holders, err := pathHolders(c, b, repo)
	if err != nil {
		return Project{}, err
	}
	remote := repo.remote()
	if holders = append(holders, remoteHolders(c, remoteKey(remote))...); len(holders) > 0 {
		return Project{}, &HeldError{Project: holders[0].project.view(b), Name: holders[0].name, Path: repo.root}
	}
	// A file system may not tell names apart by case.
	for _, p := range c.projects {
		if strings.EqualFold(p.Name, name) {
			return Project{}, fmt.Errorf("a project named %s exists in %s", p.Name, p.dir)
		}
	}
	target := filepath.Join(h.projects(), name)
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return Project{}, err
		}
		return Project{}, fmt.Errorf("the folder %s exists", target)
	}
	first := firstVersion
	made := stored{target, manifest{
		Forma: manifestForma, Version: version, ID: arch.MintProjectID(), Name: name, ProjectVersion: &first,
		Repositories: []manifestRepository{{as, remote}},
	}}
	defer holdSignals()()
	// Kept until the folder is there: a command that is killed leaves it, and a
	// later one takes the claim back.
	if err := h.pend(made); err != nil {
		return Project{}, err
	}
	defer h.unpend(made)
	if err := h.claim(made, map[string]string{as: repo.root}, repo.root); err != nil {
		return Project{}, err
	}
	if err := h.build(made); err != nil {
		h.unclaim(made, nil, true)
		return Project{}, err
	}
	b.set(made.ID, as, repo.root)
	if err := h.writeBindings(b); err != nil {
		h.unclaim(made, nil, true)
		return Project{}, errors.Join(err, os.RemoveAll(target))
	}
	return made.view(b), nil
}

// build writes a project folder beside its place and renames it there.
func (h Home) build(p stored) error {
	if err := os.MkdirAll(h.projects(), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", h.projects(), err)
	}
	// A killed creation leaves its folder. Only a holder of the lock makes one.
	left, err := filepath.Glob(filepath.Join(h.projects(), ".new-*"))
	if err != nil {
		return err
	}
	for _, dir := range left {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	tmp, err := os.MkdirTemp(h.projects(), ".new-*")
	if err != nil {
		return fmt.Errorf("create a project folder: %w", err)
	}
	defer os.RemoveAll(tmp) // gone once renamed
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	if _, err := quietGit(tmp, "init", "--quiet"); err != nil {
		return err
	}
	if err := checkIdentity(tmp); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(tmp, ManifestFile), p.manifest); err != nil {
		return err
	}
	node, err := writeGraph(filepath.Join(tmp, GraphDir), p.Name)
	if err != nil {
		return err
	}
	// The databases that forma derives are not part of the project.
	if err := os.WriteFile(filepath.Join(tmp, ".gitignore"), []byte(".forma/\n"), 0o644); err != nil {
		return err
	}
	if err := commit(tmp, "Create project "+p.Name, ManifestFile, ".gitignore", filepath.Join(GraphDir, node)); err != nil {
		return err
	}
	return os.Rename(tmp, p.dir)
}

// writeGraph writes the smallest graph that lint passes, the product node, and
// returns the name of its folder.
func writeGraph(dir, project string) (string, error) {
	id, _ := arch.Mint(arch.ProductKind)
	node := filepath.Join(dir, id)
	if err := os.MkdirAll(node, 0o755); err != nil {
		return "", err
	}
	type file struct {
		Path string `json:"path"`
		Type string `json:"type"`
	}
	err := writeJSON(filepath.Join(node, arch.NodeManifestFile), struct {
		Forma   string `json:"forma"`
		Version int    `json:"version"`
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Name    string `json:"name"`
		Files   []file `json:"files"`
	}{"node", 1, id, arch.ProductKind, strings.ReplaceAll(project, ".", "-"), []file{{"background.md", "prose"}}})
	if err != nil {
		return "", err
	}
	return id, os.WriteFile(filepath.Join(node, "background.md"), []byte("# "+project+"\n"), 0o644)
}

// commitManifest writes the manifest and commits it, or leaves it as it was.
func (p stored) commitManifest(message string) error {
	if err := readyToCommit(p.dir, ManifestFile); err != nil {
		return err
	}
	file := filepath.Join(p.dir, ManifestFile)
	before, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	if err := writeJSON(file, p.manifest); err != nil {
		return err
	}
	if err := commit(p.dir, message, ManifestFile); err != nil {
		// Where git could not stage the file, it cannot unstage it either.
		_ = unstage(p.dir, ManifestFile)
		return errors.Join(fmt.Errorf("commit %s: %w", file, err), atomicfile.Write(file, before))
	}
	return nil
}

// An Outcome is what Add did.
type Outcome int

const (
	Added   Outcome = iota // the manifest names the repository now
	Bound                  // the manifest named it; its path is recorded now
	Already                // the project had it here; nothing changed
)

// An AddResult is the project after Add, and the repository's name in it.
type AddResult struct {
	Project Project
	Name    string
	Outcome Outcome
}

// Add adds the repository dir is in to the project with the ID or name ref,
// under the name as, which defaults to the repository's folder name. A
// repository that the manifest names and this machine lacks is bound, and the
// manifest is not written. A change of the manifest is one commit.
func (h Home) Add(ref, dir, as string) (AddResult, error) {
	h.Sync() // first: it says where project folders are
	repo, err := h.repositoryToAdd(dir)
	if err != nil {
		return AddResult{}, err
	}
	if as != "" {
		if err := checkName("repository", as); err != nil {
			return AddResult{}, err
		}
	}
	// Look before locking, so that a wrong reference creates no home.
	c, err := h.scan()
	if err != nil {
		return AddResult{}, err
	}
	if _, err := c.get(ref); err != nil {
		return AddResult{}, err
	}
	unlock, err := h.lock()
	if err != nil {
		return AddResult{}, err
	}
	defer unlock()
	if c, err = h.scan(); err != nil {
		return AddResult{}, err
	}
	target, err := c.get(ref)
	if err != nil {
		return AddResult{}, err
	}
	b, err := h.readBindings()
	if err != nil {
		return AddResult{}, err
	}
	result := func(name string, o Outcome) AddResult { return AddResult{target.view(b), name, o} }

	holders, err := pathHolders(c, b, repo)
	if err != nil {
		return AddResult{}, err
	}
	remote := repo.remote()
	matches := remoteHolders(c, remoteKey(remote))
	for _, held := range append(holders, matches...) {
		if held.project.ID != target.ID {
			return AddResult{}, &HeldError{Project: held.project.view(b), Name: held.name, Path: repo.root}
		}
	}
	if len(holders) > 0 {
		if err := target.checkCommitted(holders[0].name); err != nil {
			return AddResult{}, err
		}
		// The person asked: Planar is told again, should it have lost it.
		paths := pathsOf(target, b)
		paths[holders[0].name] = repo.root
		if err := h.claim(target, paths, repo.root); err != nil {
			return AddResult{}, err
		}
		return result(holders[0].name, Already), nil
	}

	name := as
	if len(matches) > 0 { // the manifest has this remote, so the name is settled
		name = matches[0].name
		for _, m := range matches {
			if m.name == as {
				name = as
			}
		}
		if as != "" && as != name {
			return AddResult{}, fmt.Errorf("project %s has the remote of %s as %s, not %s", target.Name, repo.root, name, as)
		}
	}
	if name == "" {
		name = repo.name()
		if err := checkName("repository", name); err != nil {
			return AddResult{}, err
		}
	}
	if target.has(name) {
		path := b.path(target.ID, name)
		if _, live := at(path); live {
			return AddResult{}, fmt.Errorf("the repository %s of project %s is %s, not %s", name, target.Name, path, repo.root)
		}
		if err := target.checkCommitted(name); err != nil {
			return AddResult{}, err
		}
		// A folder name alone does not outweigh two remotes that differ.
		if named := target.remoteOf(name); as == "" && len(matches) == 0 &&
			remoteKey(named) != "" && remoteKey(remote) != "" {
			return AddResult{}, fmt.Errorf("the repository %s of project %s has the remote %s, and %s has %s: if it is that repository, add it with --as %s",
				name, target.Name, named, repo.root, remote, name)
		}
	}
	defer holdSignals()()
	outcome := Bound
	before, paths := target, pathsOf(target, b)
	if !target.has(name) {
		outcome = Added
		target.Repositories = append(slices.Clone(target.Repositories), manifestRepository{name, remote})
	}
	with := pathsOf(target, b)
	with[name] = repo.root
	if err := h.claim(target, with, repo.root); err != nil {
		return AddResult{}, err
	}
	if outcome == Added {
		if err := target.commitManifest("Add repository " + name); err != nil {
			h.unclaim(before, paths, false)
			return AddResult{}, err
		}
	}
	b.set(target.ID, name, repo.root)
	if err := h.writeBindings(b); err != nil {
		return AddResult{}, err
	}
	return result(name, outcome), nil
}
