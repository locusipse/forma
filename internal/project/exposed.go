package project

// What one project reads of another: the items it exposes, as its folder's
// commits hold them. Nothing here reads the working files of a graph or writes
// in the folder.

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

// Errors of reading another project.
var (
	ErrUnknownProject = errors.New("no project of this machine has the ID")
	ErrNoCommit       = errors.New("the project folder has no such commit")
)

// A Provider is a project whose exposed items are read.
type Provider struct{ Project Project }

// Provider finds the project with the ID. The error is ErrUnknownProject when
// no project that can be read has it.
func (h Home) Provider(id string) (*Provider, error) {
	c, err := h.scan()
	if err != nil {
		return nil, err
	}
	s, ok := c.byID(id)
	if !ok {
		return nil, errors.Join(fmt.Errorf("%w %s", ErrUnknownProject, id), c.broken())
	}
	b, err := h.readBindings()
	if err != nil {
		return nil, err
	}
	return &Provider{s.view(b)}, nil
}

// git runs git in the project folder, which must be a repository of its own:
// without this, git would answer for a repository around the home.
func (p *Provider) git(args ...string) (string, error) {
	dir := p.Project.Dir
	if top, err := git(dir, "rev-parse", "--show-toplevel"); err != nil || !sameFile(top, dir) {
		return "", fmt.Errorf("the project folder %s is not a git repository of its own", dir)
	}
	return quietGit(dir, append([]string{"--no-optional-locks", "-c", "core.autocrlf=false",
		"-c", "core.attributesFile=/dev/null", "-c", "core.excludesFile=/dev/null"}, args...)...)
}

// Head is the full hash of the project folder's last commit.
func (p *Provider) Head() (string, error) {
	return p.git("rev-parse", "--verify", "HEAD^{commit}")
}

// Uncommitted reports whether the graph has changes that no commit holds, and
// so are not read.
func (p *Provider) Uncommitted() (bool, error) {
	out, err := p.git("status", "--porcelain", "--untracked-files=all", "--", GraphDir)
	return out != "", err
}

var commitPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// has fails with ErrNoCommit when commit is not the full hash of a commit here.
func (p *Provider) has(commit string) error {
	if commitPattern.MatchString(commit) {
		if _, err := p.git("cat-file", "-e", commit+"^{commit}"); err == nil {
			return nil
		}
	}
	// A folder git cannot read is not a missing commit.
	if _, err := p.Head(); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s in %s", ErrNoCommit, commit, p.Project.Dir)
}

// version is the project's version at a commit, "" when it had none.
func (p *Provider) version(commit string) (string, error) {
	src, err := p.git("cat-file", "blob", commit+":"+ManifestFile)
	if err != nil {
		return "", err
	}
	var m manifest
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		return "", fmt.Errorf("%s of %s at %s: %w", ManifestFile, p.Project.Name, commit, err)
	}
	return m.versionText(), nil
}

// An Item is one exposed item: an entry of exposes on a node that can be
// required from outside its graph. A data model's item holds the entities it
// names.
type Item struct {
	ID       string // "" when none was minted: no link can name it
	Names    []string
	Promise  string
	Budget   *arch.Budget
	Takes    []string
	Gives    string
	Fails    []string
	Entities []arch.EntityDecl

	node string // the node's ID, which tells apart items with no ID
}

// content is what a consumer of the item sees. The order of names and of
// failures says nothing.
func (i Item) content() string {
	i.ID, i.Names, i.Fails = "", sorted(i.Names), sorted(i.Fails)
	b, _ := json.Marshal(i)
	return string(b)
}

func sorted(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return out
}

// Same reports whether two items show the same contract.
func (i Item) Same(other Item) bool { return i.content() == other.content() }

// String is the item's names.
func (i Item) String() string { return strings.Join(i.Names, ", ") }

// A State is what a project shows others at a commit.
type State struct {
	Commit  string
	Version string // "" while the project had none
	Items   []Item // in the order of the graph
}

// Item finds the item with the ID.
func (s State) Item(id string) (Item, bool) {
	for _, i := range s.Items {
		if i.ID == id && id != "" {
			return i, true
		}
	}
	return Item{}, false
}

// Find returns the item a person names: by its ID, or by a name that only one
// item has. The item may have no ID.
func (s State) Find(ref string) (Item, error) {
	if i, ok := s.Item(ref); ok {
		return i, nil
	}
	var found []Item
	for _, i := range s.Items {
		if slices.Contains(i.Names, ref) {
			found = append(found, i)
		}
	}
	switch len(found) {
	case 0:
		return Item{}, fmt.Errorf("no exposed item has the ID or name %q", ref)
	case 1:
		return found[0], nil
	}
	var ids []string
	for _, i := range found {
		if i.ID != "" {
			ids = append(ids, i.ID)
		}
	}
	return Item{}, fmt.Errorf("%d exposed items have the name %q: give the ID (%s)", len(found), ref, strings.Join(ids, ", "))
}

// At reads what the project exposes at a commit, given by its full hash. It
// fails when a node of the graph there cannot be read, because its items would
// look removed.
func (p *Provider) At(commit string) (State, error) {
	s := State{Commit: commit}
	if err := p.has(commit); err != nil {
		return s, err
	}
	var err error
	if s.Version, err = p.version(commit); err != nil {
		return s, err
	}
	if _, err := p.git("cat-file", "-e", commit+":"+GraphDir); err != nil {
		return s, nil // no graph yet
	}
	tmp, err := os.MkdirTemp("", "forma-exposed-")
	if err != nil {
		return s, err
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, "graph.tar")
	if _, err := p.git("archive", "--format=tar", "--output="+archive, commit, "--", GraphDir); err != nil {
		return s, err
	}
	if err := untar(archive, tmp); err != nil {
		return s, fmt.Errorf("read the graph of %s at %s: %w", p.Project.Name, commit, err)
	}
	dir := filepath.Join(tmp, GraphDir)
	unreadable := func(err error) (State, error) {
		return s, fmt.Errorf("the graph of project %s cannot be read at commit %s: %w", p.Project.Name, commit, err)
	}
	_, problems, err := arch.ReadNodeFolders(dir)
	if err != nil {
		return unreadable(err)
	}
	g, all, err := arch.Load(dir)
	if err != nil {
		return unreadable(err)
	}
	for _, problem := range all {
		if problem.Code == "duplicate-id" {
			problems = append(problems, problem)
		}
	}
	for _, problem := range problems {
		if problem.Severity == diag.Error {
			// The path in the temporary copy says nothing: name the node's file.
			rel, _ := filepath.Rel(tmp, problem.Loc.File)
			return unreadable(fmt.Errorf("%s: %s", filepath.ToSlash(rel), problem.Msg))
		}
	}
	for _, n := range g.Nodes {
		if !n.VisibleOutside() {
			continue
		}
		for _, ex := range n.Manifest.Exposes {
			item := Item{ID: ex.ID, Names: ex.Names, Promise: ex.Promise, Budget: ex.Budget,
				Takes: ex.Takes, Gives: ex.Gives, Fails: ex.Fails, node: n.ID}
			for _, e := range n.Manifest.Entities {
				if slices.Contains(ex.Names, e.Name) {
					item.Entities = append(item.Entities, e)
				}
			}
			s.Items = append(s.Items, item)
		}
	}
	return s, nil
}

// untar writes the regular files of the tar archive in file under dir.
func untar(file, dir string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	for r := tar.NewReader(f); ; {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !filepath.IsLocal(h.Name) {
			continue
		}
		to := filepath.Join(dir, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		b, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return err
		}
	}
}

// A VersionAt is a commit that set the project's version.
type VersionAt struct {
	Version string
	Commit  string
}

// VersionsSince lists the committed changes of the project's version after the
// commit, oldest first. The state at each holds everything committed up to it.
func (p *Provider) VersionsSince(commit string) ([]VersionAt, error) {
	if err := p.has(commit); err != nil {
		return nil, err
	}
	last, err := p.version(commit)
	if err != nil {
		return nil, err
	}
	out, err := p.git("log", "--first-parent", "--reverse", "--format=%H", commit+"..HEAD", "--", ManifestFile)
	if err != nil {
		return nil, err
	}
	var list []VersionAt
	for _, c := range strings.Fields(out) {
		v, err := p.version(c)
		if err != nil {
			return nil, err
		}
		if v != last && v != "" {
			list = append(list, VersionAt{v, c})
		}
		last = v
	}
	return list, nil
}

// versionSetAt is the commit that gave the manifest of HEAD its version.
func (p *Provider) versionSetAt(version string) (string, error) {
	out, err := p.git("log", "--first-parent", "--format=%H", "HEAD", "--", ManifestFile)
	if err != nil {
		return "", err
	}
	set := ""
	for _, c := range strings.Fields(out) {
		v, err := p.version(c)
		if err != nil {
			return "", err
		}
		if v != version {
			break
		}
		set = c
	}
	return set, nil
}
