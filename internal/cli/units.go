package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/build"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/units"
)

// forma units is what a builder reads of a project: the units of its graph,
// how each eval is run, and what the commits of its repositories say is built.
// It builds nothing. A refusal is an answer, with exit code 1; the kinds are
// graph, node, plan and repositories, the last of --at alone. A repository that
// cannot be built from is no refusal: the answer says its problem.

const (
	unitsKind    = "units"
	unitsVersion = 1
)

type unitsReport struct {
	Forma        string            `json:"forma"` // "units"
	Version      int               `json:"version"`
	Project      unitsProject      `json:"project"`
	Graph        string            `json:"graph"`
	Committed    bool              `json:"committed"` // no change of the graph is left uncommitted
	Repositories []unitsRepository `json:"repositories"`
	Units        []unitsUnit       `json:"units"` // each after those it waits on
	Selected     []string          `json:"selected"`
	Unowned      []string          `json:"unowned"` // evals of nodes that are no unit
	Results      *store.Results    `json:"results"` // the results loaded now, or null
}

type unitsProject struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

type unitsRepository struct {
	Name string `json:"name"`
	Path string `json:"path"` // "" when it is not on this machine
	Head string `json:"head"`
	Base string `json:"base"` // the commit a build starts from
	From string `json:"from"` // the build branch that commit is of
	Left string `json:"left"` // a build branch that is not merged and not gone on from
	Last int    `json:"last"` // the highest number of a build branch
	// Why a repository that is here cannot be built from, on one line. Its
	// commit fields are then empty.
	Problem string `json:"problem,omitempty"`
}

type unitsUnit struct {
	*build.Unit
	Spec  string    `json:"spec,omitempty"`
	Built unitState `json:"built"`
}

type unitState struct {
	State string `json:"state"`
	build.Built
}

type unitsRefused struct {
	Forma   string `json:"forma"`
	Version int    `json:"version"`
	stepRefusal
}

const (
	unplacedWhy = "the project has several repositories and the graph's placement.json does not say which one holds every unit"
	absentWhy   = "the repository %s is not on this machine"
)

// readUnits reads the units of a graph, and where each is built.
func readUnits(g *arch.Graph, snap store.Snapshot, p project.Project) (*units.Set, []*build.Unit, *stepRefusal) {
	set, err := units.New(g, snap)
	if err != nil {
		return nil, nil, &stepRefusal{"plan", err.Error()}
	}
	var names []string
	for _, r := range p.Repositories {
		names = append(names, r.Name)
	}
	places, problems, err := arch.LoadPlacement(g, &arch.Repositories{Names: names})
	if err != nil {
		return nil, nil, &stepRefusal{"graph", err.Error()}
	}
	for _, problem := range problems {
		if problem.Severity == diag.Error {
			return nil, nil, &stepRefusal{"graph", problem.String()}
		}
	}
	all, err := build.All(snap, set, places, names)
	if err != nil {
		return nil, nil, &stepRefusal{"plan", err.Error()}
	}
	return set, all, nil
}

// A codeState is a repository on this machine as a build of it would find it,
// and what the commits there record as built.
type codeState struct {
	unitsRepository
	records map[string]build.Built
}

// readRepository reads a repository of the project that is on this machine.
// With recorded, it reads what was built too: the records in the history of at,
// or of the commit a build starts from when at is "". A repository that cannot
// be built from has a problem, and of its commits nothing is given. An at that
// is no commit of it is refused.
func readRepository(r project.Repository, at string, recorded bool) (*codeState, *stepRefusal) {
	repo := build.Repo{Dir: r.Path}
	tip := ""
	if at != "" {
		var err error
		if tip, err = repo.Commit(at); err != nil {
			return nil, &stepRefusal{"repositories", r.Name + " has no commit " + at}
		}
	}
	s := &codeState{unitsRepository: unitsRepository{Name: r.Name, Path: r.Path}}
	if err := s.read(repo, tip, recorded); err != nil {
		s.unitsRepository = unitsRepository{Name: r.Name, Path: r.Path, Last: s.Last,
			Problem: strings.Join(strings.Fields(err.Error()), " ")}
		s.records = nil
	}
	return s, nil
}

func (s *codeState) read(repo build.Repo, tip string, recorded bool) (err error) {
	// Build branches are numbered over all repositories, so this one is read
	// also where nothing else can be.
	if s.Last, err = repo.Last(); err != nil {
		return err
	}
	if s.Head, err = repo.Head(); err != nil {
		return errors.New("it has no commit to build from")
	}
	if s.Base, s.From, err = repo.Base(); err != nil {
		return err
	}
	if s.Left, err = repo.Left(s.Last, s.From); err != nil {
		return err
	}
	if tip == "" {
		tip = s.Base
	}
	if whole, err := repo.Whole(tip); err != nil {
		return err
	} else if !whole {
		return fmt.Errorf("it is a shallow clone, so what was built in it cannot be told: run git fetch --unshallow in %s", repo.Dir)
	}
	if recorded {
		s.records, err = repo.Records(tip)
	}
	return err
}

func runUnits(args []string, out, errw io.Writer) int {
	set := newFlags("units", "<project>", errw)
	node := set.String("node", "", "select only the units of this node or cluster, and what they require")
	var specs multi
	set.Var(&specs, "spec", "give the spec of this unit; may be repeated")
	var at multi
	set.Var(&at, "at", "NAME=COMMIT: read what is built in the repository NAME from this commit's history; may be repeated")
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nWrites JSON: what a builder needs of the project. It builds and changes nothing.")
		fmt.Fprintln(errw, "Exit codes: 0 answered, 1 refused (the answer says why), 2 usage or I/O error.")
	}
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		set.Usage()
		return ExitUsage
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	p, err := h.Get(pos[0])
	if err != nil {
		return fail(errw, err)
	}
	commits, err := commitsAt(at, p)
	if err != nil {
		return fail(errw, err)
	}
	report, refused, err := unitsOf(p, *node, specs, commits, errw)
	switch {
	case err != nil:
		return fail(errw, err)
	case refused != nil:
		if code := writeAnswer(unitsRefused{unitsKind, unitsVersion, *refused}, out, errw); code != ExitOK {
			return code
		}
		return ExitProblems
	}
	return writeAnswer(report, out, errw)
}

// commitsAt reads the --at flags: a commit by repository name.
func commitsAt(at []string, p project.Project) (map[string]string, error) {
	out := map[string]string{}
	for _, given := range at {
		name, commit, ok := strings.Cut(given, "=")
		switch {
		case !ok || name == "" || commit == "" || strings.HasPrefix(commit, "-"):
			return nil, fmt.Errorf("--at is NAME=COMMIT, not %q", given)
		case !slices.ContainsFunc(p.Repositories, func(r project.Repository) bool { return r.Name == name }):
			return nil, fmt.Errorf("--at: %s has no repository %q", p.Name, name)
		case out[name] != "":
			return nil, fmt.Errorf("--at is given twice for %s", name)
		}
		out[name] = commit
	}
	return out, nil
}

func unitsOf(p project.Project, node string, specs []string, at map[string]string, errw io.Writer) (*unitsReport, *stepRefusal, error) {
	gp, err := openGraphProject(p.Dir)
	if err != nil {
		return nil, &stepRefusal{"graph", err.Error()}, nil
	}
	g, snap, err := gp.readGraph()
	if err != nil {
		return nil, &stepRefusal{"graph", errorText(err)}, nil
	}
	set, all, refused := readUnits(g, snap, p)
	if refused != nil {
		return nil, refused, nil
	}
	dirty, err := project.Uncommitted(p.Dir, project.GraphDir)
	if err != nil {
		return nil, &stepRefusal{"graph", err.Error()}, nil
	}
	for _, spec := range specs {
		if !slices.ContainsFunc(all, func(u *build.Unit) bool { return u.Unit == spec }) {
			return nil, nil, fmt.Errorf("--spec: the graph has no unit %q", spec)
		}
	}
	selected := all
	if node != "" {
		n, err := g.Resolve(node)
		if err != nil {
			return nil, &stepRefusal{"node", err.Error()}, nil
		}
		_, names := build.Cluster(n, set)
		if len(names) == 0 {
			return nil, &stepRefusal{"node", n.Path + " has no unit and lands on none"}, nil
		}
		selected = build.Closure(all, names)
	}
	report := &unitsReport{Forma: unitsKind, Version: unitsVersion,
		Project: unitsProject{p.ID, p.Name, p.Dir}, Graph: snap.Built, Committed: !dirty,
		Repositories: []unitsRepository{}, Units: []unitsUnit{}, Selected: []string{}, Unowned: []string{}}

	for _, u := range selected {
		report.Selected = append(report.Selected, u.Unit)
	}
	placed := map[string]bool{} // repositories that hold a unit
	for _, u := range all {
		placed[u.Repository] = true
	}
	// What was built, of each repository that can be read.
	records := map[string]map[string]build.Built{}
	for _, r := range p.Repositories {
		listed := unitsRepository{Name: r.Name, Path: r.Path}
		switch {
		case r.Path == "" && at[r.Name] != "":
			return nil, &stepRefusal{"repositories", fmt.Sprintf(absentWhy, r.Name)}, nil
		case r.Path != "":
			s, refused := readRepository(r, at[r.Name], placed[r.Name])
			if refused != nil {
				return nil, refused, nil
			}
			listed = s.unitsRepository
			if s.Problem == "" {
				records[r.Name] = s.records
			}
		}
		report.Repositories = append(report.Repositories, listed)
	}

	owned := map[string]bool{}
	for _, u := range all {
		for _, e := range u.Evals {
			owned[e.ID] = true
		}
		state := unitState{build.StateUnknown, build.NoBuild()}
		if of, read := records[u.Repository]; read {
			if state.State = u.State(of); state.State != build.StateNever {
				state.Built = of[u.ID]
			}
		}
		one := unitsUnit{Unit: u, Built: state}
		if slices.Contains(specs, u.Unit) {
			one.Spec = string(set.Spec(set.Unit(u.Unit)))
		}
		report.Units = append(report.Units, one)
	}
	doc, err := store.NewEvalsDoc(snap)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range doc.Evals {
		if !owned[e.ID] {
			report.Unowned = append(report.Unowned, e.ID)
		}
	}
	report.Results, err = loadedResults(gp, errw)
	return report, nil, err
}

// loadedResults is the results file that was loaded last, or nil when there is
// none or it is damaged.
func loadedResults(p graphProject, errw io.Writer) (*store.Results, error) {
	data, err := os.ReadFile(p.resultsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	results, bad := store.ParseResults(data)
	if results == nil {
		fmt.Fprintf(errw, "forma: warning: %s is damaged and is not read: %s\n", p.resultsPath(), strings.Join(bad, "; "))
	}
	return results, nil
}
