package project

// The links of a project: requires entries of its nodes that name an item
// another project exposes. A link is read and checked against the other
// project's commits. Only the node.json files of this project are written.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/diag"
)

// The states of a link.
const (
	LinkCurrent    = "current"    // the item is as it was checked
	LinkChanged    = "changed"    // it differs, and the record was not moved
	LinkMoved      = "moved"      // this command moved the record
	LinkBroken     = "broken"     // the other project no longer exposes the item
	LinkUnresolved = "unresolved" // the other project or the record cannot be read
)

// A LinkStatus is one link and what the other project says about it.
type LinkStatus struct {
	Node         string        `json:"node"` // the ID of the node that holds it
	NodeName     string        `json:"node_name"`
	NodeKind     string        `json:"-"`
	OtherProject string        `json:"other_project"`
	OtherName    string        `json:"other_project_name"` // "" when unknown
	Item         string        `json:"item"`
	ItemNames    []string      `json:"item_names"` // as they are now, else as checked
	Follow       string        `json:"follow"`
	Checked      arch.Checked  `json:"checked"`
	Was          *arch.Checked `json:"was,omitempty"` // the record before it moved
	State        string        `json:"state"`
	Resolves     bool          `json:"resolves"`
	// The committed changes of the other project's version after the checked
	// commit; nil when they cannot be counted.
	VersionsBehind *int            `json:"versions_behind"`
	Versions       []VersionChange `json:"versions"`
	Uncommitted    bool            `json:"uncommitted"` // the other graph has changes that are not read
	Problem        string          `json:"problem,omitempty"`
	Refused        string          `json:"refused,omitempty"` // why the record could not be written

	ItemNode string `json:"-"` // the node that exposes the item now, or ""
	file     string // the node's manifest
}

// A VersionChange is one version after the checked commit.
type VersionChange struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// Whether the item differs from the version before; nil when the graph of
	// either cannot be read.
	ChangesItem *bool `json:"changes_item"`
}

// A LinkReport is the links of a project.
type LinkReport struct {
	Project string       `json:"project"` // the ID of the project that holds them
	Commit  string       `json:"commit,omitempty"`
	Links   []LinkStatus `json:"links"`
	// The manifests of these links, relative to the project folder, that hold
	// changes no commit has: a record there may be in no commit. Set by check
	// and move, without the files they refused to write.
	Uncommitted []string `json:"-"`
}

// Broken reports whether a link of the report is broken.
func (r LinkReport) Broken() bool {
	return slices.ContainsFunc(r.Links, func(l LinkStatus) bool { return l.State == LinkBroken })
}

// Refused reports whether a record could not be written.
func (r LinkReport) Refused() bool {
	return slices.ContainsFunc(r.Links, func(l LinkStatus) bool { return l.Refused != "" })
}

// graphOf loads the graph of a project from its working files. A graph with
// errors is refused: a node that cannot be read would hide its links.
func graphOf(p Project) (*arch.Graph, error) {
	g, problem, err := loadGraph(p)
	if err == nil && problem != "" {
		err = fmt.Errorf("the graph of project %s has errors: run forma lint %s (%s)", p.Name, ShellWord(p.Dir), problem)
	}
	if err != nil {
		return nil, err
	}
	return g, nil
}

// loadGraph is the graph and its first error, "" when it has none.
func loadGraph(p Project) (*arch.Graph, string, error) {
	g, problems, err := arch.Load(filepath.Join(p.Dir, GraphDir))
	if err != nil {
		return nil, "", err
	}
	for _, problem := range problems {
		if problem.Severity == diag.Error {
			return g, problem.Msg, nil
		}
	}
	return g, "", nil
}

// A source is another project as one command reads it.
type source struct {
	from        *Provider
	head        State
	uncommitted bool
	cache       *StateCache
	err         error // why it cannot be read
}

// sources reads each other project once.
type sources struct {
	h     Home
	found map[string]*source
	cache *StateCache
}

func (h Home) sources() sources {
	return sources{h: h, found: map[string]*source{}, cache: &StateCache{}}
}

func (s sources) get(id string) *source {
	if got := s.found[id]; got != nil {
		return got
	}
	got := &source{cache: s.cache}
	s.found[id] = got
	got.err = func() error {
		from, err := s.h.Provider(id)
		if err != nil {
			return err
		}
		from.cache = s.cache
		got.from = from
		head, err := from.Head()
		if err != nil {
			return err
		}
		if got.uncommitted, err = from.Uncommitted(); err != nil {
			return err
		}
		got.head, err = got.at(head)
		return err
	}()
	return got
}

// key names something of the other project in the cache.
func (s *source) key(parts ...string) string {
	return s.from.Project.Dir + "\x00" + strings.Join(parts, "\x00")
}

func (s *source) at(commit string) (State, error) {
	if state, ok := s.cache.states[s.key(commit)]; ok {
		return state, nil
	}
	state, err := s.from.At(commit)
	if err == nil {
		keep(&s.cache.states, s.key(commit), state)
	}
	return state, err
}

// checkedState is the other project at the commit of a record, which must be
// in the history of its folder: a rewritten history leaves it behind.
func (s *source) checkedState(commit string) (State, error) {
	// Only a yes is kept: a commit that is missing may be fetched later.
	if key := s.key(commit, s.head.Commit); !s.cache.ancestor[key] {
		if err := s.from.has(commit); err != nil {
			return State{}, err
		}
		if _, err := s.from.git("merge-base", "--is-ancestor", commit, s.head.Commit); err != nil {
			return State{}, fmt.Errorf("%w in its history: %s in %s", ErrNoCommit, commit, s.from.Project.Dir)
		}
		keep(&s.cache.ancestor, key, true)
	}
	return s.at(commit)
}

// latest is the record of a link checked against the other project now.
func (s *source) latest() arch.Checked {
	return arch.Checked{Version: s.head.Version, Commit: s.head.Commit}
}

// status reads what the other project says about one link. It writes nothing.
func (s sources) status(n *arch.Node, req arch.Requirement) LinkStatus {
	out := LinkStatus{Node: n.ID, NodeName: n.Path, NodeKind: n.Kind, OtherProject: req.Project, Item: req.Item,
		ItemNames: []string{}, Follow: req.Follow, Checked: *req.Checked, State: LinkUnresolved,
		Versions: []VersionChange{}, file: n.File()}
	from := s.get(req.Project)
	if from.from != nil {
		out.OtherName = from.from.Project.Name
		out.Uncommitted = from.uncommitted
	}
	if from.err != nil {
		out.Problem = from.err.Error()
		return out
	}
	now, exposed := from.head.Item(req.Item)
	was, checkedErr := from.checkedState(req.Checked.Commit)
	then, had := was.Item(req.Item)
	if exposed {
		out.ItemNames, out.ItemNode = now.Names, now.node
	} else if had {
		out.ItemNames = then.Names
	}
	if checkedErr == nil {
		out.versions(from, then, had)
	}
	switch {
	case !exposed:
		out.State = LinkBroken
		out.Problem = fmt.Sprintf("project %s no longer exposes the item", out.OtherName)
	case errors.Is(checkedErr, ErrNoCommit):
		out.Problem = checkedErr.Error() + ": forma link move records the latest commit"
	case checkedErr != nil:
		out.Problem = checkedErr.Error()
	default:
		out.Resolves = true
		out.State = LinkCurrent
		if !had || !then.Same(now) {
			out.State = LinkChanged
		}
	}
	return out
}

// versions fills in the versions after the checked commit. then is the item
// there, when had is true.
func (l *LinkStatus) versions(from *source, then Item, had bool) {
	key := from.key(l.Checked.Commit, from.head.Commit, l.Item)
	if kept, ok := from.cache.since[key]; ok {
		count := len(kept)
		l.VersionsBehind, l.Versions = &count, slices.Clone(kept)
		return
	}
	list, err := from.from.VersionsSince(l.Checked.Commit)
	if err != nil {
		return
	}
	count := len(list)
	l.VersionsBehind = &count
	defer func() { keep(&from.cache.since, key, slices.Clone(l.Versions)) }()
	known := true
	for _, v := range list {
		change := VersionChange{Version: v.Version, Commit: v.Commit}
		state, err := from.at(v.Commit)
		if err == nil {
			item, has := state.Item(l.Item)
			if known {
				differs := has != had || has && !item.Same(then)
				change.ChangesItem = &differs
			}
			then, had = item, has
		}
		known = err == nil
		l.Versions = append(l.Versions, change)
	}
}

// statuses is every link of the graph, in the order of its nodes.
func (s sources) statuses(g *arch.Graph) []LinkStatus {
	out := []LinkStatus{}
	for _, n := range g.Nodes {
		for _, req := range n.Manifest.Requires {
			if req.IsLink() {
				out = append(out, s.status(n, req))
			}
		}
	}
	return out
}

// Links reports the links of the project with the ID or name ref. It writes
// nothing.
func (h Home) Links(ref string) (LinkReport, error) {
	p, err := h.Get(ref)
	if err != nil {
		return LinkReport{}, err
	}
	g, err := graphOf(p)
	if err != nil {
		return LinkReport{}, err
	}
	return LinkReport{Project: p.ID, Links: h.sources().statuses(g)}, nil
}

// lockedGraph takes the home's lock and loads the project with the ID or name
// ref and its graph. The caller releases.
func (h Home) lockedGraph(ref string) (p Project, g *arch.Graph, release func(), err error) {
	// Look before locking, so that a wrong reference creates no home.
	if _, err = h.Get(ref); err != nil {
		return p, nil, nil, err
	}
	release, err = h.lock()
	if err != nil {
		return p, nil, nil, err
	}
	if p, err = h.Get(ref); err == nil {
		g, err = graphOf(p)
	}
	if err != nil {
		release()
		return p, nil, nil, err
	}
	return p, g, release, nil
}

// AddLink links a node of the project to an item another project exposes, as
// one commit of the node's manifest. item is its ID, or a name only one
// exposed item there has.
func (h Home) AddLink(ref, node, other, item string, pinned bool) (LinkStatus, error) {
	var none LinkStatus
	p, g, release, err := h.lockedGraph(ref)
	if err != nil {
		return none, err
	}
	defer release()
	add, err := h.newLink(p, g, node, other, item, pinned)
	if err != nil {
		return none, err
	}
	n, found, target, req, read := add.node, add.item, add.target, add.req, add.read
	if add.had {
		return none, fmt.Errorf("%s already links to %s of project %s", n.Path, found, target.Name)
	}
	rel, err := filepath.Rel(p.Dir, n.File())
	if err != nil {
		return none, err
	}
	if err := readyToCommit(p.Dir, rel); err != nil {
		return none, err
	}
	raw, err := os.ReadFile(n.File())
	if err != nil {
		return none, fmt.Errorf("read %s: %w", n.File(), err)
	}
	next, err := arch.AddLink(raw, req)
	if err != nil {
		return none, fmt.Errorf("%s: %w", n.File(), err)
	}
	message := fmt.Sprintf("Link %s to %s of %s", n.Path, found, target.Name)
	if _, err := writeCommitted(p, message, []rewrite{{n.File(), rel, raw, next}}); err != nil {
		return none, err
	}
	h.tellLinks(p)
	return read.status(n, req), nil
}

// CheckLinks reads each other project and moves the record of every following
// link whose item changed, as one commit. A file with changes that are not
// committed is left as it is, and its links say why.
func (h Home) CheckLinks(ref string) (LinkReport, error) {
	p, g, release, err := h.lockedGraph(ref)
	if err != nil {
		return LinkReport{}, err
	}
	defer release()
	read := h.sources()
	r := LinkReport{Project: p.ID, Links: read.statuses(g)}
	var move []int
	for i, l := range r.Links {
		if l.State == LinkChanged && l.Follow == arch.FollowLatest {
			move = append(move, i)
		}
	}
	if r.Commit, err = read.move(p, r.Links, move); err != nil {
		return r, err
	}
	h.tellLinks(p)
	r.Uncommitted, err = uncommittedManifests(p, r.Links)
	return r, err
}

// MoveLink moves the record of one link of a node to the other project's last
// commit, pinned or not. item is its ID or a name it has.
func (h Home) MoveLink(ref, node, item string) (LinkReport, error) {
	p, g, release, err := h.lockedGraph(ref)
	if err != nil {
		return LinkReport{}, err
	}
	defer release()
	n, err := g.Resolve(node)
	if err != nil {
		return LinkReport{}, err
	}
	read := h.sources()
	var links, found []LinkStatus
	for _, req := range n.Manifest.Requires {
		if req.IsLink() {
			links = append(links, read.status(n, req))
		}
	}
	for _, l := range links {
		if l.Item == item || slices.Contains(l.ItemNames, item) {
			found = append(found, l)
		}
	}
	switch {
	case len(found) == 0:
		return LinkReport{}, fmt.Errorf("%s has no link to an item with the ID or name %q", n.Path, item)
	case len(found) > 1:
		var ids []string
		for _, l := range found {
			ids = append(ids, l.Item+" of "+l.OtherProject)
		}
		return LinkReport{}, fmt.Errorf("%s has %d links that fit %q: give the ID (%s)", n.Path, len(found), item, strings.Join(ids, ", "))
	}
	r := LinkReport{Project: p.ID, Links: found}
	l := found[0]
	from := read.get(l.OtherProject)
	switch {
	case from.err != nil:
		return r, fmt.Errorf("the link is unresolved and its record is not moved: %w", from.err)
	case l.State == LinkBroken:
		return r, fmt.Errorf("the link is broken and its record is not moved: %s", l.Problem)
	case l.Checked == from.latest():
		h.tellLinks(p)
		r.Uncommitted, err = uncommittedManifests(p, r.Links)
		return r, err
	}
	if r.Commit, err = read.move(p, r.Links, []int{0}); err != nil {
		return r, err
	}
	if refused := r.Links[0].Refused; refused != "" {
		return r, errors.New(refused)
	}
	h.tellLinks(p)
	return r, nil
}

// uncommittedManifests is the files of the links that differ from the last
// commit, as a command killed before its commit leaves one.
func uncommittedManifests(p Project, links []LinkStatus) ([]string, error) {
	var out []string
	for _, l := range links {
		rel, err := filepath.Rel(p.Dir, l.file)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(rel)
		if l.Refused != "" || slices.Contains(out, rel) {
			continue
		}
		status, err := quietGit(p.Dir, "status", "--porcelain", "--", rel)
		if err != nil {
			return nil, err
		}
		if status != "" {
			out = append(out, rel)
		}
	}
	return out, nil
}

// A rewrite is a new content of a file of a project folder.
type rewrite struct {
	file, rel    string
	before, next []byte
}

// move writes the latest record of the links at the indexes and commits the
// files together. It returns the commit, "" when nothing was written.
func (s sources) move(p Project, links []LinkStatus, at []int) (string, error) {
	var files []string
	for _, i := range at {
		if !slices.Contains(files, links[i].file) {
			files = append(files, links[i].file)
		}
	}
	var writes []rewrite
	var moved []int
	for _, file := range files {
		rel, err := filepath.Rel(p.Dir, file)
		if err != nil {
			return "", err
		}
		var mine []int
		for _, i := range at {
			if links[i].file == file {
				mine = append(mine, i)
			}
		}
		if err := readyToCommit(p.Dir, rel); err != nil {
			for _, i := range mine {
				links[i].Refused = err.Error()
			}
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", file, err)
		}
		next := raw
		for _, i := range mine {
			l := links[i]
			if next, err = arch.SetChecked(next, l.OtherProject, l.Item, s.get(l.OtherProject).latest()); err != nil {
				return "", fmt.Errorf("%s: %w", file, err)
			}
		}
		writes = append(writes, rewrite{file, rel, raw, next})
		moved = append(moved, mine...)
	}
	if len(writes) == 0 {
		return "", nil
	}
	message := "Move a link record"
	if len(moved) > 1 {
		message = fmt.Sprintf("Move %d link records", len(moved))
	}
	commit, err := writeCommitted(p, message, writes)
	if err != nil {
		return "", err
	}
	for _, i := range moved {
		l := &links[i]
		was, latest := l.Checked, s.get(l.OtherProject).latest()
		none := 0
		l.Was, l.Checked, l.State, l.Resolves, l.Problem = &was, latest, LinkMoved, true, ""
		l.VersionsBehind, l.Versions = &none, []VersionChange{}
	}
	return commit, nil
}

// writeCommitted writes the files and makes one commit of them, or leaves them
// as they were. The graph must lint afterwards.
func writeCommitted(p Project, message string, writes []rewrite) (commitHash string, err error) {
	defer holdSignals()()
	var written []rewrite
	restore := func(cause error) (string, error) {
		errs := []error{cause}
		for _, w := range written {
			// Where git could not stage the file, it cannot unstage it either.
			_ = unstage(p.Dir, w.rel)
			errs = append(errs, atomicfile.Write(w.file, w.before))
		}
		return "", errors.Join(errs...)
	}
	var rels []string
	for _, w := range writes {
		if err := atomicfile.Write(w.file, w.next); err != nil {
			return restore(err)
		}
		written = append(written, w)
		rels = append(rels, w.rel)
	}
	// The files are put back, so forma lint would not show what was wrong.
	if _, problem, err := loadGraph(p); err != nil {
		return restore(err)
	} else if problem != "" {
		return restore(fmt.Errorf("nothing was written: the graph of project %s would have an error (%s)", p.Name, problem))
	}
	if err := commit(p.Dir, message, rels...); err != nil {
		return restore(fmt.Errorf("commit in %s: %w", p.Dir, err))
	}
	return quietGit(p.Dir, "rev-parse", "--verify", "HEAD^{commit}")
}

// A newLink is a link that may be written: the node that holds it, the item it
// names and the project that exposes it.
type newLink struct {
	node   *arch.Node
	item   Item
	target Project
	req    arch.Requirement
	read   sources
	had    bool // the node has it already
}

// newLink checks that a node of g, the graph of p, may link to an item of
// another project, and makes the requirement. Nothing is written.
func (h Home) newLink(p Project, g *arch.Graph, node, other, item string, pinned bool) (add newLink, err error) {
	n, err := g.Resolve(node)
	if err != nil {
		return add, err
	}
	if n.IsRecord() || n.Kind == arch.ProductKind || n.Kind == "outside" {
		return add, fmt.Errorf("%s is of kind %s, which has no requires and cannot hold a link", n.Path, n.Kind)
	}
	target, err := h.Get(other)
	if err != nil {
		return add, err
	}
	if target.ID == p.ID {
		return add, fmt.Errorf("a link reaches another project, and %s is this one", other)
	}
	read := h.sources()
	from := read.get(target.ID)
	if from.err != nil {
		return add, from.err
	}
	found, err := from.head.Find(item)
	if err != nil {
		var ambiguous *AmbiguousError
		if errors.As(err, &ambiguous) {
			ambiguous.Graph = filepath.Join(target.Dir, GraphDir)
		}
		if from.uncommitted {
			err = fmt.Errorf("%w (project %s has changes that are not committed, and they are not read)", err, target.Name)
		}
		return add, err
	}
	if found.ID == "" {
		return add, fmt.Errorf("the item %s of project %s has no ID: mint one with forma id --expose %s %s %s, commit it there, then link",
			found, target.Name, ShellWord(found.Names[0]), ShellWord(filepath.Join(target.Dir, GraphDir)), ShellWord(found.node))
	}
	req := arch.Requirement{Project: target.ID, Item: found.ID, Follow: arch.FollowLatest}
	if pinned {
		req.Follow = arch.FollowPinned
	}
	had := slices.ContainsFunc(n.Manifest.Requires, func(r arch.Requirement) bool {
		return r.Project == req.Project && r.Item == req.Item
	})
	checked := from.latest()
	req.Checked = &checked
	return newLink{n, found, target, req, read, had}, nil
}
