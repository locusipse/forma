package cli

// What the terminal screen and the plain overview of a project show. It is
// computed by the code of the commands: the queries of forma query, the links
// of forma link list, the specs forma green checks and the units as forma units
// states them. Nothing here changes the graph.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/build"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/units"
)

// The most specs a node's detail lists: each is generated to compare it.
const maxSpecs = 40

// The facts of a project as the files were when each was first asked for.
// Its methods may be called at the same time.
type facts struct {
	home    project.Home
	project project.Project
	err     error // why the project cannot be read

	graph    func() (*loadedGraph, error)
	links    func() (map[string][]project.LinkStatus, error) // by node ID
	queue    func() ([]queuedRecord, error)
	sections func() []*section
}

// A loadedGraph is the graph of the project, the rows of its view and what
// is looked up in them.
type loadedGraph struct {
	p        graphProject
	g        *arch.Graph
	snap     store.Snapshot
	rows     map[string]store.NodeRow
	children map[string][]store.NodeRow // by parent ID, "" for the top
	about    map[string][]store.NodeRow // by node ID: the records about it
	set      func() (*units.Set, error)
}

// newFacts reads the project with the ID given. Everything else is read when
// it is asked for.
func newFacts(h project.Home, id string) *facts {
	f := &facts{home: h}
	if f.project, f.err = h.Get(id); f.err != nil {
		// Its project.json may be what cannot be read.
		if _, problems, err := h.List(); err == nil {
			for _, p := range problems {
				f.err = fmt.Errorf("%w\n%w", f.err, p.Err)
			}
		}
	}
	// Before anything of the graph is read: what was cut short is put back.
	if f.err == nil {
		f.err = settled(f.project.Dir, io.Discard)
	}
	f.graph = sync.OnceValues(f.load)
	f.links = sync.OnceValues(f.readLinks)
	f.queue = sync.OnceValues(f.readQueue)
	f.sections = sync.OnceValue(f.readSections)
	return f
}

func (f *facts) load() (*loadedGraph, error) {
	if f.err != nil {
		return nil, f.err
	}
	if err := settled(f.project.Dir, io.Discard); err != nil {
		return nil, err
	}
	p, err := openGraphProject(f.project.Dir)
	if err != nil {
		return nil, err
	}
	g, snap, err := p.readGraph()
	if err != nil {
		return nil, err
	}
	if !store.Current(p.viewPath(), snap.Hash) {
		if err := p.writeView(snap, io.Discard); err != nil {
			return nil, err
		}
	}
	l := &loadedGraph{p: p, g: g, snap: snap, rows: map[string]store.NodeRow{},
		children: map[string][]store.NodeRow{}, about: map[string][]store.NodeRow{}}
	for _, r := range snap.Nodes {
		l.rows[r.ID] = r
		l.children[r.Parent] = append(l.children[r.Parent], r)
	}
	for _, e := range snap.Edges {
		if e.Rel == "about" {
			l.about[e.Dst] = append(l.about[e.Dst], l.rows[e.Src])
		}
	}
	l.set = sync.OnceValues(func() (*units.Set, error) { return units.New(g, snap) })
	return l, nil
}

// query runs one query of forma query on the view and decodes its answer.
func (l *loadedGraph) query(answer any, name string, args ...string) error {
	b, err := l.p.queryViewOf(l.snap.Hash, name, args...)
	if errors.Is(err, errViewMoved) {
		return errors.New("the graph changed on disk: press r")
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, answer)
}

// quoted is text of the graph in a detail. Every line of it is indented, so
// that it cannot be taken for a heading.
func quoted(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(lineEnds.Replace(s), "\n"), "\n", "\n  ")
}

// lineEnds makes one of everything a screen may take for the end of a line.
var lineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// errorText is an error in full: the problems of a graph with lint errors, as
// the commands report them.
func errorText(err error) string {
	var refused *lintErrors
	if errors.As(err, &refused) {
		var said bytes.Buffer
		refused.report(&said, "nothing of it is shown")
		return strings.TrimRight(said.String(), "\n")
	}
	return err.Error()
}

// readLinks reads the links of the graph that is loaded, as a server of the
// project does.
func (f *facts) readLinks() (map[string][]project.LinkStatus, error) {
	l, err := f.graph()
	if err != nil {
		return nil, err
	}
	out := map[string][]project.LinkStatus{}
	for _, link := range f.home.GraphLinks(l.g, &project.StateCache{}) {
		out[link.Node] = append(out[link.Node], link)
	}
	return out, nil
}

// A queuedRecord is one row of forma query queue.
type queuedRecord struct {
	store.Ref
	About  []string `json:"about"`
	Intent string   `json:"intent"`
}

func (f *facts) readQueue() ([]queuedRecord, error) {
	l, err := f.graph()
	if err != nil {
		return nil, err
	}
	var answer struct {
		Queue []queuedRecord `json:"queue"`
	}
	err = l.query(&answer, "queue")
	return answer.Queue, err
}

// A section is one kind of thing that is stale, broken or behind.
type section struct {
	id, title, about string
	entries          []entry
	err              error // why it cannot be told
}

// An entry is one line of a section.
type entry struct {
	id, title, status string
	tone              etui.Tone
	detail            string
	unknown           bool // it could not be read
}

// readSections is what is stale, never built, broken and behind. A link that
// is behind is not stale and is apart.
func (f *facts) readSections() []*section {
	var out []*section
	if f.err == nil {
		s := &section{id: "repositories", title: "Repositories not on this machine",
			about: "A repository of the project has no folder here, so what is built in it cannot be told."}
		for _, r := range f.project.Repositories {
			if r.Path == "" {
				why := "The repository " + r.Name + " is not on this machine."
				if r.Remote != "" {
					why += "\nIts remote is " + r.Remote + "."
				}
				s.entries = append(s.entries, entry{id: r.Name, title: r.Name, status: "missing", tone: etui.Bad,
					detail: why, unknown: true})
			}
		}
		if len(s.entries) > 0 {
			out = append(out, s)
		}
	}
	add := func(id, title, about string, read func() ([]entry, error)) {
		s := &section{id: id, title: title, about: about}
		s.entries, s.err = read()
		out = append(out, s)
	}
	add("build", "Never built or stale", "Units that no build holds as they are now, and why.", f.unbuilt)
	add("results", "Stale results", "Nodes with results of evals that are of another version of the graph.", f.staleResults)
	add("specs", "Specs not current", "Generated specs that are missing or differ from the graph. forma spec writes them.", f.staleSpecs)
	add("broken", "Broken links", "Links to an item the other project no longer exposes.",
		f.linkEntries(func(l project.LinkStatus) bool { return l.State == project.LinkBroken }))
	add("check", "Links to check", "Links whose item changed and whose record was not moved, and links that cannot be read. forma link check reads them.",
		f.linkEntries(func(l project.LinkStatus) bool {
			return l.State == project.LinkChanged || l.State == project.LinkUnresolved
		}))
	add("behind", "Behind, not stale", "Links with versions of the other project after the one they were checked against. Nothing is stale because of it.",
		f.linkEntries(func(l project.LinkStatus) bool {
			return l.State != project.LinkBroken && l.VersionsBehind != nil && *l.VersionsBehind > 0
		}))
	return out
}

// unbuiltWords says why a unit that is not built is listed.
var unbuiltWords = map[string]string{
	build.StateNever:   "never built",
	build.StateChanged: "changed",
	build.StateUndone:  "its code was removed or reverted",
}

// unbuilt is the units that no commit of a build holds as they are now, as
// forma units states them.
func (f *facts) unbuilt() ([]entry, error) {
	l, err := f.graph()
	if err != nil {
		return nil, err
	}
	_, all, refused := readUnits(l.g, l.snap, f.project)
	if refused != nil {
		return nil, errors.New(refused.Why)
	}
	states := map[string]*codeState{} // by repository
	var out []entry
	for _, u := range all {
		why := "" // why it cannot be told
		s := states[u.Repository]
		if s == nil {
			i := slices.IndexFunc(f.project.Repositories, func(r project.Repository) bool { return r.Name == u.Repository })
			switch {
			case u.Repository == "":
				why = unplacedWhy
			case i < 0 || f.project.Repositories[i].Path == "":
				why = fmt.Sprintf(absentWhy, u.Repository)
			default:
				s, _ = readRepository(f.project.Repositories[i], "", true) // no commit is named: nothing is refused
				states[u.Repository] = s
			}
		}
		if s != nil && s.Problem != "" {
			why = u.Repository + ": " + s.Problem
		}
		e := entry{id: u.ID, title: u.Unit, tone: etui.Attention}
		switch {
		case why != "":
			e.status, e.tone, e.unknown = "cannot tell", etui.Bad, true
			e.detail = "Whether it is built cannot be told: " + why + "."
		default:
			state := u.State(s.records)
			if state == build.StateBuilt {
				continue
			}
			e.status = unbuiltWords[state]
			e.detail = unbuiltDetail(u, e.status)
		}
		out = append(out, e)
	}
	return out, nil
}

func unbuiltDetail(u *build.Unit, why string) string {
	return fmt.Sprintf("Why: %s\nRepository: %s\nSpec: %s", why, u.Repository, units.SpecPath(u.Unit))
}

func (f *facts) staleResults() ([]entry, error) {
	l, err := f.graph()
	if err != nil {
		return nil, err
	}
	var answer struct {
		Nodes []struct {
			store.Ref
			Counts store.Counts `json:"counts"`
		} `json:"nodes"`
	}
	if err := l.query(&answer, "status"); err != nil {
		return nil, err
	}
	var out []entry
	for _, n := range answer.Nodes {
		c := n.Counts
		if c.Stale == 0 {
			continue
		}
		status, tone := "stale", etui.Attention
		if c.StaleFail > 0 {
			status, tone = "stale, had failed", etui.Bad
		}
		out = append(out, entry{id: n.ID, title: n.Name, status: status, tone: tone,
			detail: fmt.Sprintf("%d results are of another version of the graph; %d of them said fail.", c.Stale, c.StaleFail)})
	}
	return out, nil
}

func (f *facts) staleSpecs() ([]entry, error) {
	l, err := f.graph()
	if err != nil {
		return nil, err
	}
	set, err := l.set()
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, u := range set.Units {
		state, err := specState(l.p.root, set, u.Name)
		if err != nil {
			return nil, err
		}
		if state != "" {
			out = append(out, entry{id: u.Row.ID, title: u.Name, status: state, tone: etui.Attention,
				detail: fmt.Sprintf("The spec %s is %s.", filepath.ToSlash(units.SpecPath(u.Name)), state)})
		}
	}
	return out, nil
}

func (f *facts) linkEntries(want func(project.LinkStatus) bool) func() ([]entry, error) {
	return func() ([]entry, error) {
		links, err := f.links()
		if err != nil {
			return nil, err
		}
		l, err := f.graph()
		if err != nil {
			return nil, err
		}
		var out []entry
		for _, row := range l.snap.Nodes {
			for _, link := range links[row.ID] {
				if !want(link) {
					continue
				}
				e := entry{id: row.ID + " " + link.OtherProject + " " + link.Item,
					title:  row.Name + " -> " + linkTarget(link),
					status: link.State, tone: etui.Attention, unknown: link.State == project.LinkUnresolved,
					detail: linkWords(link)}
				if link.State == project.LinkBroken {
					e.tone = etui.Bad
				}
				out = append(out, e)
			}
		}
		return out, nil
	}
}

// linkTarget names the item of another project that a link reaches.
func linkTarget(l project.LinkStatus) string {
	name, item := l.OtherName, strings.Join(l.ItemNames, ", ")
	if name == "" {
		name = l.OtherProject
	}
	if item == "" {
		item = l.Item
	}
	return item + " of " + name
}

// linkWords is a link and its state in words.
func linkWords(l project.LinkStatus) string {
	s := fmt.Sprintf("%s (linked project, %s): %s", linkTarget(l), l.Follow, l.State)
	if n := l.VersionsBehind; n != nil && *n > 0 {
		s += "\n" + behindWords(l)
	}
	if l.Problem != "" {
		s += "\n" + l.Problem
	}
	return s
}

// nodeDetail is a node's thread by level: the system it is in, what uses it,
// what it relies on, the specs generated from it and the records about it.
func (f *facts) nodeDetail(id string) (string, error) {
	l, err := f.graph()
	if err != nil {
		return "", err
	}
	row, ok := l.rows[id]
	if !ok {
		return "", errors.New("the node is no longer in the graph: press r")
	}
	n := l.g.ByID(id)
	if n.IsRecord() {
		return f.recordDetail(id)
	}
	var b strings.Builder
	say := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	say("%s  %s", row.Kind, row.ID)
	if row.Status != "" {
		say("status: %s", row.Status)
	}
	if row.Intent != "" {
		say("%s", quoted(row.Intent))
	}

	say("\nSystem")
	if row.System == "" {
		say("  none")
	} else {
		say("  %s", row.System)
	}

	say("\nUsed by")
	var near struct {
		RequiredBy []store.Ref `json:"required_by"`
	}
	if err := l.query(&near, "neighbours", id); err != nil {
		return "", err
	}
	used := false
	for _, r := range near.RequiredBy {
		used = true
		say("  %s (%s)", r.Name, r.Kind)
	}
	if fam, _ := arch.FamilyOf(row.Kind); fam == arch.FamilyArchitecture {
		var on struct {
			Features []store.Step `json:"features"`
		}
		if err := l.query(&on, "dependents", id); err != nil {
			return "", err
		}
		for _, s := range on.Features {
			used = true
			say("  feature %s, %d away", s.Name, s.Depth)
		}
	}
	if !used {
		say("  nothing")
	}

	say("\nRelies on")
	var reached struct {
		Requires   []store.Step `json:"requires"`
		Components []store.Step `json:"components"`
	}
	name := "closure"
	if row.Kind == "feature" {
		name = "thread"
	}
	if err := l.query(&reached, name, id); err != nil {
		return "", err
	}
	steps := append(reached.Requires, reached.Components...)
	for _, s := range steps {
		say("  %d  %s (%s)", s.Depth, s.Name, s.Kind)
	}
	links, err := f.links()
	linked := false
	if err != nil {
		say("  links: %s", err)
	}
	for _, from := range append([]store.Step{{Ref: store.Ref{ID: id, Name: row.Name}}}, steps...) {
		for _, link := range links[from.ID] {
			linked = true
			say("  linked, from %s: %s", from.Name, strings.ReplaceAll(linkWords(link), "\n", "\n    "))
		}
	}
	if len(steps) == 0 && !linked && err == nil {
		say("  nothing")
	}

	say("\nSpecs generated from it")
	set, err := l.set()
	if err != nil {
		say("  %s", err)
	} else {
		_, names := build.Cluster(n, set)
		for i, name := range names {
			if i == maxSpecs {
				say("  and %d more", len(names)-i)
				break
			}
			state, err := specState(l.p.root, set, name)
			if err != nil {
				return "", err
			}
			if state == "" {
				state = "current"
			}
			say("  %s  %s", units.SpecPath(name), state)
		}
		if len(names) == 0 {
			say("  none")
		}
	}

	say("\nRecords about it")
	for _, r := range l.about[id] {
		say("  %s %s: %s", r.Kind, r.Name, r.Status)
	}
	if len(l.about[id]) == 0 {
		say("  none")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// recordDetail is a record as forma query record answers it, and of a
// proposal the edits it holds.
func (f *facts) recordDetail(id string) (string, error) {
	l, err := f.graph()
	if err != nil {
		return "", err
	}
	row, ok := l.rows[id]
	if !ok {
		return "", errors.New("the record is no longer in the graph: press r")
	}
	var b strings.Builder
	say := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	say("%s, %s  %s", row.Kind, row.Status, row.ID)
	if row.Kind == arch.DropKind {
		say("\n%s", quoted(row.Text))
		return b.String(), nil
	}
	var answer struct {
		Records []struct {
			Text      string   `json:"text"`
			Options   []string `json:"options"`
			Recommend string   `json:"recommend"`
			Answer    string   `json:"answer"`
			Notes     string   `json:"notes"`
			Undo      string   `json:"undo"`
			About     []struct {
				Name, Kind, Intent string
			} `json:"about"`
			Change *store.ChangeRow `json:"change"`
		} `json:"records"`
		Decisions []struct {
			Name, Intent string
		} `json:"decisions"`
	}
	if err := l.query(&answer, "record", id); err != nil {
		return "", err
	}
	r := answer.Records[0]
	if row.Intent != "" {
		say("%s", quoted(row.Intent))
	}
	say("\nAbout")
	for _, a := range r.About {
		say("  %s (%s)", a.Name, a.Kind)
	}
	if r.Text != "" {
		say("\n%s", quoted(r.Text))
	}
	if len(r.Options) > 0 {
		say("\nAnswers")
		for _, o := range r.Options {
			say("  - %s", strings.TrimSpace(quoted(o)))
		}
	}
	for _, field := range [][2]string{{"Recommended", r.Recommend}, {"Answered", r.Answer}, {"To undo", r.Undo}, {"Notes", r.Notes}} {
		if field[1] != "" {
			say("\n%s\n%s", field[0], quoted(field[1]))
		}
	}
	if len(answer.Decisions) > 0 {
		say("\nDecisions that bind it")
		for _, d := range answer.Decisions {
			say("  %s: %s", d.Name, strings.TrimSpace(quoted(d.Intent)))
		}
	}
	if c := r.Change; c != nil {
		if c.Applies {
			say("\nEdits: they apply to the graph as it is")
		} else {
			say("\nEdits: they cannot be applied: %s", c.Why)
		}
		for _, file := range c.Files {
			say("  %s", file)
		}
		var report changeReport
		if len(c.Report) > 0 && json.Unmarshal(c.Report, &report) == nil {
			say("\nNodes it touches, as proposed")
			for _, n := range report.Impact.Nodes.Added {
				say("  added %s (%s)", n.Name, n.Kind)
			}
			for _, n := range report.Impact.Nodes.Changed {
				say("  changed %s (%s)", n.Name, n.Kind)
			}
			for _, n := range report.Impact.Nodes.Removed {
				say("  removed %s (%s)", n.Name, n.Kind)
			}
			for _, u := range report.Impact.Units {
				say("  unit goes stale: %s", u.Name)
			}
		}
		diff, err := l.g.ByID(id).ChangeBytes()
		if err != nil {
			return "", err
		}
		say("\n%s", diff)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}
