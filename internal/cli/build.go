package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/build"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/units"
)

// forma build-step is what the run of a build executes: what to build, the
// branch and worktrees, what a turn of the builder or the judge is given, what
// the builder writes, the evals that name a command, the commit of a unit
// that passed, the results and the clean up. A step that runs commands holds a
// lock of the project while it does, which --stop waits for. A step run again, also after it
// was killed, gives the same end. A step's refusal is one of graph,
// uncommitted, node, plan, repositories, dirty, graph-changed, branch,
// worktree, work, too-large, conflict, undoes, merged, waits or failed.

// buildRunner names the results a build writes.
const buildRunner = "forma build"

// The folder of Forma's home that holds the worktrees of builds.
const buildsDir = "builds"

const buildUsageText = `Usage: forma build-step plan    <project> [--node NODE]
       forma build-step unit    <project> --unit U --graph H
       forma build-step prepare <project> --unit U --graph H --branch B --base C [--fresh]
       forma build-step look    <project> --unit U --graph H --branch B [--judge]           (what to open on the standard input)
       forma build-step write   <project> --unit U --graph H --branch B                     (files on the standard input)
       forma build-step take    <project> --unit U --graph H --branch B
       forma build-step check   <project> --unit U --graph H --branch B --base C --tree T [--timeout D]
       forma build-step settle  <project> --unit U --graph H                          (outcomes on the standard input)
       forma build-step commit  <project> --unit U --graph H --branch B --base C --tree T  (outcomes on the standard input)
       forma build-step record  <project> --graph H --branch B                        (failures on the standard input)
       forma build-step clean   <project> [--branch B]
These are the steps of the build workflow. Each takes --home DIR for Forma's home and --git JSON for
the person's git settings.
`

var (
	buildBranch = regexp.MustCompile("^" + build.BranchPrefix + "[1-9][0-9]*$")
	objectName  = regexp.MustCompile("^([0-9a-f]{40}|[0-9a-f]{64})$")
)

// A buildStep is one step on one project.
type buildStep struct {
	home    project.Home
	project project.Project
	g       *arch.Graph
	snap    store.Snapshot
	set     *units.Set
	all     []*build.Unit

	unit, graph, branch, base, tree, node string
	fresh, judge                          bool
	timeout                               time.Duration

	out, errw io.Writer
}

// What each step must be given.
var buildSteps = map[string][]string{
	"plan":    nil,
	"unit":    {"unit", "graph"},
	"prepare": {"unit", "graph", "branch", "base"},
	"look":    {"unit", "graph", "branch"},
	"write":   {"unit", "graph", "branch"},
	"take":    {"unit", "graph", "branch"},
	"check":   {"unit", "graph", "branch", "base", "tree"},
	"settle":  {"unit", "graph"},
	"commit":  {"unit", "graph", "branch", "base", "tree"},
	"record":  {"graph", "branch"},
	"clean":   nil,
}

func runBuildStep(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errw, buildUsageText)
		return ExitUsage
	}
	what := args[0]
	if what == "-h" || what == "--help" || what == "help" {
		fmt.Fprint(out, buildUsageText)
		return ExitOK
	}
	needs, known := buildSteps[what]
	if !known {
		fmt.Fprintf(errw, "forma: unknown build step %q\n\n%s", what, buildUsageText)
		return ExitUsage
	}
	x := &buildStep{out: out, errw: errw}
	set := newFlags("build-step "+what, "<project>", errw)
	home := set.String("home", "", "Forma's home (default: $FORMA_HOME or ~/.forma)")
	users := set.String("git", "", gitUsage)
	set.StringVar(&x.unit, "unit", "", "the unit's dotted name")
	set.StringVar(&x.graph, "graph", "", "the graph hash that plan gave")
	set.StringVar(&x.branch, "branch", "", "the build branch that plan gave")
	set.StringVar(&x.base, "base", "", "the commit the work starts from")
	set.StringVar(&x.tree, "tree", "", "the tree that take gave")
	set.StringVar(&x.node, "node", "", "build only what this node or cluster needs")
	set.BoolVar(&x.fresh, "fresh", false, "with prepare: drop what was written and start again at the branch")
	set.BoolVar(&x.judge, "judge", false, "with look: what the judge is given, not the builder")
	set.DurationVar(&x.timeout, "timeout", 5*time.Minute, "with check: the most one command may take")
	pos, code, ok := parse(set, args[1:])
	if !ok {
		return code
	}
	if len(pos) != 1 {
		fmt.Fprint(errw, buildUsageText)
		return ExitUsage
	}
	for _, name := range needs {
		if set.Lookup(name).Value.String() == "" {
			return fail(errw, fmt.Errorf("build-step %s needs --%s", what, name))
		}
	}
	switch {
	case x.branch != "" && !buildBranch.MatchString(x.branch):
		return fail(errw, fmt.Errorf("--branch is %s<number>, not %q", build.BranchPrefix, x.branch))
	case x.base != "" && !objectName.MatchString(x.base), x.tree != "" && !objectName.MatchString(x.tree):
		return fail(errw, errors.New("--base and --tree are full object names"))
	}
	if err := gitUsers(*users); err != nil {
		return fail(errw, err)
	}
	var err error
	if x.home, x.project, err = stepProject(*home, pos[0]); err != nil {
		return fail(errw, err)
	}
	if what == "clean" {
		return x.clean()
	}
	if refused := x.load(); refused != nil {
		return x.answer(refused)
	}
	if what != "plan" && x.graph != x.snap.Built {
		return x.refuse("graph-changed", "the graph changed since the build was planned")
	}
	switch what {
	case "plan":
		return x.plan()
	case "record":
		return x.record()
	}
	u := x.find(x.unit)
	if u == nil {
		return fail(errw, fmt.Errorf("the graph has no unit %q", x.unit))
	}
	switch what {
	case "unit", "look", "check", "settle", "commit":
		// Which accept lines can be run depends on what is built by now.
		if u.Evals, err = x.evals(u); err != nil {
			return fail(errw, err)
		}
	}
	if what == "unit" {
		return x.answer(map[string]any{"unit": u, "spec": string(x.set.Spec(x.set.Unit(u.Unit))), "graph": x.graph})
	}
	if what == "settle" {
		return x.settle(u)
	}
	repo, refused := x.repo(u.Repository)
	if refused != nil {
		return x.answer(refused)
	}
	switch what {
	case "prepare":
		return x.prepare(u, repo)
	case "look":
		return x.look(u, repo)
	case "write":
		return x.write(u, repo)
	case "take":
		return x.take(u, repo)
	case "check":
		return x.check(u, repo)
	}
	return x.commit(u, repo)
}

func (x *buildStep) answer(v any) int { return writeAnswer(v, x.out, x.errw) }

func (x *buildStep) refuse(kind, why string) int { return x.answer(stepRefusal{kind, why}) }

// held reports whether a unit is built, on the branch where there is one. One
// whose repository is not here is not.
func (x *buildStep) held(u *build.Unit) (bool, error) {
	repo, refused := x.repo(u.Repository)
	if refused != nil {
		return false, nil
	}
	tip, err := x.tip(repo)
	if err != nil {
		return false, err
	}
	records, err := repo.Records(tip)
	return holds(records[u.ID], u), err
}

// evals is the evals a build of u runs or skips as things stand: its own, where
// an accept line that needs a unit that is not built is a skip that names it,
// and the accept lines of other units that all they need is built for.
func (x *buildStep) evals(u *build.Unit) ([]build.Eval, error) {
	held := map[string]bool{}
	missing := func(e build.Eval) (string, error) {
		for _, name := range e.Needs {
			is, known := held[name]
			if !known {
				var err error
				if is, err = x.held(x.find(name)); err != nil {
					return "", err
				}
				held[name] = is
			}
			if !is {
				return name, nil
			}
		}
		return "", nil
	}
	out := []build.Eval{}
	for _, e := range u.Evals {
		name, err := missing(e)
		if err != nil {
			return nil, err
		}
		if name != "" {
			e.Method, e.Commands, e.Why = build.NotRun, nil, "it needs "+name+", which is not built"
		}
		out = append(out, e)
	}
	for _, e := range u.Shared {
		if name, err := missing(e); err != nil {
			return nil, err
		} else if name == "" {
			out = append(out, e)
		}
	}
	return out, nil
}

// load reads the graph, which must lint, and its units.
func (x *buildStep) load() *stepRefusal {
	var said bytes.Buffer
	read, _, ok := openForImpact(x.project.Dir, "the project's graph", &said)
	if !ok {
		return &stepRefusal{"graph", strings.TrimSpace(said.String())}
	}
	x.g, x.snap = read.G, read.Snap
	return x.units()
}

// units reads the units of the graph that is loaded, and where each is built.
func (x *buildStep) units() *stepRefusal {
	set, err := units.New(x.g, x.snap)
	if err != nil {
		return &stepRefusal{"plan", err.Error()}
	}
	x.set = set
	var names []string
	for _, r := range x.project.Repositories {
		names = append(names, r.Name)
	}
	places, problems, err := arch.LoadPlacement(x.g, &arch.Repositories{Names: names})
	if err != nil {
		return &stepRefusal{"graph", err.Error()}
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			return &stepRefusal{"graph", p.String()}
		}
	}
	if x.all, err = build.All(x.snap, set, places, names); err != nil {
		return &stepRefusal{"plan", err.Error()}
	}
	return nil
}

func (x *buildStep) find(name string) *build.Unit {
	for _, u := range x.all {
		if u.Unit == name {
			return u
		}
	}
	return nil
}

// repo is a repository of the project on this machine.
func (x *buildStep) repo(name string) (build.Repo, *stepRefusal) {
	if name == "" {
		return build.Repo{}, &stepRefusal{"repositories", "the project has several repositories and the graph's placement.json does not say which one holds every unit"}
	}
	for _, r := range x.project.Repositories {
		if r.Name == name && r.Path != "" {
			return build.Repo{Dir: r.Path}, nil
		}
	}
	return build.Repo{}, &stepRefusal{"repositories", "the repository " + name + " is not on this machine"}
}

// tip is where the build stands in a repository: its branch, and before there
// is one, the commit it would start from.
func (x *buildStep) tip(repo build.Repo) (string, error) {
	if x.branch != "" {
		if tip, err := repo.Tip(x.branch); err != nil || tip != "" {
			return tip, err
		}
	}
	tip, _, _, err := repo.Base()
	return tip, err
}

// folder holds the worktrees of the build, or of all the project's builds when
// no branch is named, outside every repository.
func (x *buildStep) folder() (string, error) {
	home, err := filepath.EvalSymlinks(x.home.Dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, buildsDir, x.project.ID, strings.ReplaceAll(x.branch, "/", "-")), nil
}

// The most of the gate's summary, which Centurion cuts off at 16 KB.
const maxPlanSummary = 15000

// maxNamed is how many accept lines that are not run the gate names, of each reason.
const maxNamed = 5

type planRepository struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Base string `json:"base"`           // the commit the branch starts from
	From string `json:"from,omitempty"` // the build branch that commit is of
	Left string `json:"left,omitempty"` // a build branch that is not merged and not gone on from
}

type buildPlan struct {
	Project      string            `json:"project"`
	Name         string            `json:"name"`
	Graph        string            `json:"graph"`
	Branch       string            `json:"branch"`
	Repositories []planRepository  `json:"repositories"`
	Waves        [][]*build.Unit   `json:"waves"`
	Reasons      map[string]string `json:"reasons"`
	Built        []string          `json:"built"`
	// Set when the gate cannot show the commands of all that is built: the only
	// units whose commands run again at the end.
	Only    []string `json:"only,omitempty"`
	Summary string   `json:"summary"`
}

func (x *buildStep) plan() int {
	p, refused, err := x.planned()
	switch {
	case err != nil:
		return fail(x.errw, err)
	case refused != nil:
		return x.answer(refused)
	}
	return x.answer(p)
}

// A repoState is what a build of one repository would start from, and what
// the commits there record as built.
type repoState struct {
	repo          build.Repo
	base, from    string
	last          int
	records       map[string]build.Built
	buildsOnThere bool
}

// reader reads each repository once. One that cannot be built from is refused.
func (x *buildStep) reader() func(name string) (*repoState, *stepRefusal, error) {
	states := map[string]*repoState{}
	return func(name string) (*repoState, *stepRefusal, error) {
		if s := states[name]; s != nil {
			return s, nil, nil
		}
		repo, refused := x.repo(name)
		if refused != nil {
			return nil, refused, nil
		}
		s := &repoState{repo: repo}
		var err error
		if s.base, s.from, s.last, err = repo.Base(); err != nil {
			return nil, &stepRefusal{"repositories", name + " has no commit to build from: " + err.Error()}, nil
		}
		if s.records, err = repo.Records(s.base); err != nil {
			return nil, nil, err
		}
		states[name] = s
		return s, nil, nil
	}
}

// why is why a build would build a unit, "" when it is built and current.
func (s *repoState) why(u *build.Unit) string {
	switch r, had := s.records[u.ID]; {
	case holds(r, u):
		return ""
	case had && r.Key == u.Key:
		return "its code was removed or reverted"
	case had:
		return "changed"
	}
	return "never built"
}

// planned says what a build would do. It writes nothing.
func (x *buildStep) planned() (*buildPlan, *stepRefusal, error) {
	dirty, err := project.Uncommitted(x.project.Dir, project.GraphDir)
	if err != nil {
		return nil, &stepRefusal{"graph", err.Error()}, nil
	}
	if dirty {
		return nil, &stepRefusal{"uncommitted", "the graph has changes that are not committed: commit or restore them in " + x.project.Dir + ", then run build again"}, nil
	}
	selected := x.all
	if x.node != "" {
		n, err := x.g.Resolve(x.node)
		if err != nil {
			return nil, &stepRefusal{"node", err.Error()}, nil
		}
		_, names := build.Cluster(n, x.set)
		if len(names) == 0 {
			return nil, &stepRefusal{"node", n.Path + " has no unit and lands on none"}, nil
		}
		selected = build.Closure(x.all, names)
	}
	read := x.reader()
	todo, built := []*build.Unit{}, []string{}
	reasons := map[string]string{}
	for _, u := range selected {
		s, refused, err := read(u.Repository)
		if err != nil {
			return nil, nil, err
		} else if refused != nil {
			refused.Why = u.Unit + ": " + refused.Why
			return nil, refused, nil
		}
		why := s.why(u)
		if why == "" {
			built = append(built, u.Unit)
			continue
		}
		reasons[u.Unit] = why
		todo = append(todo, u)
		s.buildsOnThere = true
	}
	// The repositories of the units looked at.
	states := map[string]bool{}
	for _, u := range selected {
		states[u.Repository] = true
	}
	// A number no repository has: the branch of this name is this build's alone.
	last := 0
	for _, r := range x.project.Repositories {
		if r.Path == "" {
			continue
		}
		n, err := build.Repo{Dir: r.Path}.Last()
		if err != nil && states[r.Name] {
			return nil, nil, err
		}
		last = max(last, n)
	}
	// What was built before, anywhere in the project, is checked again at the end.
	var again []*build.Unit
	for _, u := range x.all {
		s, refused, err := read(u.Repository)
		if err != nil {
			return nil, nil, err
		}
		if refused == nil && holds(s.records[u.ID], u) && !slices.Contains(todo, u) {
			again = append(again, u)
		}
	}
	branch := build.BranchPrefix + strconv.Itoa(last+1)

	repositories := []planRepository{}
	for _, r := range x.project.Repositories {
		if !states[r.Name] {
			continue
		}
		s, _, err := read(r.Name)
		if err != nil {
			return nil, nil, err
		}
		if s == nil || !s.buildsOnThere {
			continue
		}
		changed, err := s.repo.Changed()
		if err != nil {
			return nil, nil, err
		}
		if changed > 0 {
			return nil, &stepRefusal{"dirty", fmt.Sprintf("%s has %d files with changes that are not committed: commit or set them aside, then run build again", r.Path, changed)}, nil
		}
		if err := s.repo.CanCommit(); err != nil {
			return nil, &stepRefusal{"repositories", err.Error()}, nil
		}
		left, err := s.repo.Left(s.last, s.from)
		if err != nil {
			return nil, nil, err
		}
		repositories = append(repositories, planRepository{r.Name, r.Path, s.base, s.from, left})
	}
	build.Order(todo)
	waves := build.Waves(todo)
	var only []string
	summary := x.summary(waves, again, 0, reasons, repositories, branch, built)
	if len(summary) > maxPlanSummary && x.node != "" {
		// A part is shorter only when the rest is not run again.
		for _, u := range selected {
			only = append(only, u.Unit)
		}
		part := slices.DeleteFunc(slices.Clone(again), func(u *build.Unit) bool { return !slices.Contains(selected, u) })
		summary = x.summary(waves, part, len(again)-len(part), reasons, repositories, branch, built)
	}
	if len(summary) > maxPlanSummary {
		return nil, &stepRefusal{"too-large", "the gate cannot show every command and unit of this build: build a part with --node"}, nil
	}
	return &buildPlan{
		Project: x.project.ID, Name: x.project.Name, Graph: x.snap.Built, Branch: branch,
		Repositories: repositories, Waves: waves, Reasons: reasons, Built: built,
		Only: only, Summary: summary,
	}, nil, nil
}

// holds reports whether a record is of the unit as it is now, with its code
// still there.
func holds(r build.Built, u *build.Unit) bool { return r.Key == u.Key && len(r.Undone) == 0 }

// unowned is the evals of the graph that belong to no unit, so no build runs
// them.
func (x *buildStep) unowned() ([]store.EvalEntry, error) {
	doc, err := store.NewEvalsDoc(x.snap)
	if err != nil {
		return nil, err
	}
	owned := map[string]bool{}
	for _, u := range x.all {
		for _, e := range u.Evals {
			owned[e.ID] = true
		}
	}
	return slices.DeleteFunc(doc.Evals, func(e store.EvalEntry) bool { return owned[e.ID] }), nil
}

// summary is what the person approves, without the cost.
func (x *buildStep) summary(waves [][]*build.Unit, again []*build.Unit, notAgain int, reasons map[string]string, repositories []planRepository, branch string, done []string) string {
	built := len(done)
	if len(waves) == 0 {
		return fmt.Sprintf("Nothing to build: %d units are built and current.", built)
	}
	count, judged, skipped, none := 0, 0, 0, 0
	var commands, lines []string
	unmet := map[string]string{} // accept lines, and a unit each lacks
	// What is there when the build ends, if every unit of it passes.
	there := map[string]bool{}
	for _, name := range done {
		there[name] = true
	}
	for _, wave := range waves {
		for _, u := range wave {
			there[u.Unit] = true
		}
	}
	missing := func(e build.Eval) string {
		for _, name := range e.Needs {
			if !there[name] {
				return name
			}
		}
		return ""
	}
	counted := map[string]bool{}
	count1 := func(e build.Eval) {
		if !counted[e.ID] {
			counted[e.ID] = true
			switch e.Method {
			case build.ByJudge:
				judged++
			case build.NotRun:
				skipped++
			}
		}
	}
	list := func(e build.Eval) {
		for _, argv := range e.Commands {
			if c := "  " + strings.Join(argv, " "); !slices.Contains(commands, c) {
				commands = append(commands, c)
			}
		}
	}
	for i, wave := range waves {
		var names []string
		for _, u := range wave {
			count++
			names = append(names, fmt.Sprintf("%s (%s, %s)", u.Unit, u.Repository, reasons[u.Unit]))
			if len(u.Evals) == 0 {
				none++
			}
			for _, e := range u.Evals {
				list(e)
				if name := missing(e); name != "" {
					unmet[e.ID] = name
					e.Method = build.NotRun
				}
				count1(e)
			}
			// An accept line another unit owns is not run either.
			for _, e := range u.Shared {
				if name := missing(e); name != "" {
					unmet[e.ID] = name
				}
			}
		}
		lines = append(lines, fmt.Sprintf("Wave %d: %s", i+1, strings.Join(names, ", ")))
	}
	head := []string{fmt.Sprintf("Build %d %s of %s from the graph; %d built and current.", count, plural(count, "unit", "units"), x.project.Name, built), ""}
	for _, r := range repositories {
		from := r.Base[:12]
		if r.From != "" {
			from = r.From + " (" + from + "), which holds builds that are not merged"
		}
		head = append(head, fmt.Sprintf("%s: new branch %s from %s. Your checkout is not touched.", r.Name, branch, from))
		if r.Left != "" {
			head = append(head, "  "+r.Left+" is not merged and your checkout has moved past where it started: what it built is built again.")
		}
	}
	for _, u := range again {
		for _, e := range u.Evals {
			list(e)
		}
	}
	// An accept line of a unit that is built, that a unit of this build completes.
	for _, wave := range waves {
		for _, u := range wave {
			for _, e := range u.Shared {
				if missing(e) == "" {
					count1(e)
				}
			}
		}
	}
	head = append(head, "")
	if len(commands) > 0 {
		head = append(head, "These commands of the evals run on this machine as you, with no sandbox, on code a model wrote"+
			" (those of units built before run again at the end):")
		head = append(head, commands...)
	} else {
		head = append(head, "No eval names a command.")
	}
	if notAgain > 0 {
		head = append(head, fmt.Sprintf("%d units built before are outside this part and the gate has no room for their commands:"+
			" they are not run again, and are recorded as skipped.", notAgain))
	}
	head = append(head, "", fmt.Sprintf("A judge, not the builder, reads the code for %d evals. %d cannot be run and are skipped. %d units have no eval.", judged, skipped, none), "")
	apart := map[string]bool{}
	for _, wave := range waves {
		for _, u := range wave {
			for _, e := range slices.Concat(u.Evals, u.Shared) {
				if e.Why == build.Apart {
					apart[e.ID] = true
				}
			}
		}
	}
	// A few are named and the rest counted: they must not fill the gate.
	few := func(ids []string, say func(id string) string, rest string) {
		for i, id := range ids {
			if i == maxNamed {
				head = append(head, fmt.Sprintf("%d more %s.", len(ids)-i, rest), "")
				break
			}
			head = append(head, say(id), "")
		}
	}
	few(slices.Sorted(maps.Keys(apart)), func(id string) string {
		return id + " is about units in more than one repository: no build runs it, and it is skipped."
	}, "are about units in more than one repository and are skipped")
	few(slices.Sorted(maps.Keys(unmet)), func(id string) string {
		return fmt.Sprintf("%s needs %s, which this build does not build: it is not run.", id, unmet[id])
	}, "need a unit this build does not build and are not run")
	if others, err := x.unowned(); err == nil && len(others) > 0 {
		head = append(head, fmt.Sprintf("%d evals are of nodes that are no unit: no build runs them, and they are skipped.", len(others)), "")
	}
	return strings.Join(append(head, lines...), "\n") + "\n\nNothing is merged, pushed or deleted."
}

// prepare makes the branch, when there is none, and gives a worktree at its
// tip.
func (x *buildStep) prepare(u *build.Unit, repo build.Repo) int {
	unlock, err := x.home.Lock()
	if err != nil {
		return fail(x.errw, err)
	}
	defer unlock()
	if tip, err := repo.Tip(x.branch); err != nil {
		return fail(x.errw, err)
	} else if tip == "" {
		// Before the first write in the repository.
		if changed, err := repo.Changed(); err != nil {
			return fail(x.errw, err)
		} else if changed > 0 {
			return x.refuse("dirty", repo.Dir+" has changes that are not committed")
		}
	}
	tip, err := repo.Branch(x.branch, x.base)
	if err != nil {
		return x.refuse("branch", err.Error())
	}
	dir, err := x.worktree(u)
	if err != nil {
		return fail(x.errw, err)
	}
	ready := dir + ".ready"
	// One that is whole is kept: it may hold the builder's work.
	at, readErr := os.ReadFile(ready)
	if _, err := repo.Linked(dir); err == nil && readErr == nil && !x.fresh {
		tip = string(at)
	} else {
		os.Remove(ready)
		if err := repo.AddWorktree(dir, tip); err != nil {
			return fail(x.errw, err)
		}
		if err := atomicfile.Write(ready, []byte(tip)); err != nil {
			return fail(x.errw, err)
		}
	}
	return x.answer(map[string]any{"unit": u.Unit, "repository": u.Repository, "path": u.Path, "branch": x.branch, "tip": tip, "worktree": dir})
}

// worktree is where the builder of a unit works.
func (x *buildStep) worktree(u *build.Unit) (string, error) {
	folder, err := x.folder()
	return filepath.Join(folder, "unit-"+u.Unit), err
}

// opened is the builder's worktree, which prepare made.
func (x *buildStep) opened(u *build.Unit, repo build.Repo) (build.Worktree, *stepRefusal) {
	dir, err := x.worktree(u)
	if err == nil {
		var w build.Worktree
		if w, err = repo.Linked(dir); err == nil {
			return w, nil
		}
	}
	return build.Worktree{}, &stepRefusal{"worktree", err.Error()}
}

// The most of a spec, and of what failed, that a turn is given.
const (
	maxSpec     = 40000
	maxFailures = 8000
)

// A judgedEval is an eval as the judge is given it.
type judgedEval struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"`
	Text  string   `json:"text"`
	Given []string `json:"given,omitempty"`
	When  []string `json:"when,omitempty"`
	Then  []string `json:"then,omitempty"`
}

// look gives the task of one turn: of the builder, the spec of the unit and
// the files of its worktree; of the judge, the evals that need judgment beside
// them. Neither is given the other's.
func (x *buildStep) look(u *build.Unit, repo build.Repo) int {
	var in struct {
		Open     []string `json:"open"`
		Failures string   `json:"failures"`
	}
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return fail(x.errw, fmt.Errorf("read what to open: %w", err))
	}
	w, refused := x.opened(u, repo)
	if refused != nil {
		return x.answer(refused)
	}
	spec := string(x.set.Spec(x.set.Unit(u.Unit)))
	if len(spec) > maxSpec {
		return x.refuse("too-large", fmt.Sprintf("the spec of %s is %d bytes, and a turn is given at most %d: cut the unit into parts", u.Unit, len(spec), maxSpec))
	}
	var hidden func(string) bool
	if !x.judge {
		hidden = build.Hidden(x.all, u)
	}
	view, err := repo.View(w, u.Path, in.Open, hidden)
	if err != nil {
		return x.refuse("work", err.Error())
	}
	task := struct {
		Task     string       `json:"task"`
		Unit     string       `json:"unit"`
		Path     string       `json:"path"`
		Language string       `json:"language"`
		Spec     string       `json:"spec"`
		Evals    []judgedEval `json:"evals,omitempty"`
		Failures string       `json:"failures,omitempty"`
		build.View
	}{Task: "build", Unit: u.Unit, Path: u.Path, Language: u.Language, Spec: spec, View: view}
	if x.judge {
		task.Task = "judge"
		for _, e := range u.Evals {
			if e.Method == build.ByJudge {
				task.Evals = append(task.Evals, judgedEval{e.ID, e.Kind, e.Text, e.Given, e.When, e.Then})
			}
		}
	} else if task.Failures = in.Failures; len(task.Failures) > maxFailures {
		task.Failures = strings.ToValidUTF8(task.Failures[:maxFailures], "")
	}
	b, err := json.Marshal(task)
	if err != nil {
		return fail(x.errw, err)
	}
	// The names of the files of this turn, which a judge's pass is kept with.
	given := []string{}
	for _, f := range view.Opened {
		given = append(given, f.Path)
	}
	return x.answer(map[string]any{"task": string(b), "given": given})
}

// write does what the builder's reply says, in its worktree.
func (x *buildStep) write(u *build.Unit, repo build.Repo) int {
	var in struct {
		Write  []build.Write `json:"write"`
		Delete []string      `json:"delete"`
	}
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return fail(x.errw, fmt.Errorf("read the files: %w", err))
	}
	w, refused := x.opened(u, repo)
	if refused != nil {
		return x.answer(refused)
	}
	not, err := repo.Apply(w, in.Write, in.Delete)
	if err != nil {
		return fail(x.errw, err)
	}
	return x.answer(map[string]any{"not_written": not})
}

// take reads the builder's work as a tree: the files of the worktree, as a
// change to the commit checked out there, which the answer gives as the base
// of check and commit.
func (x *buildStep) take(u *build.Unit, repo build.Repo) int {
	w, refused := x.opened(u, repo)
	if refused != nil {
		return x.answer(refused)
	}
	tree, files, err := repo.Snapshot(w.Path, w.Head)
	if err != nil {
		return x.refuse("work", err.Error())
	}
	return x.answer(map[string]any{"unit": u.Unit, "tree": tree, "base": w.Head, "files": files})
}

// conflict answers a merge that failed.
func (x *buildStep) conflict(err error) int {
	var c *build.ConflictError
	if errors.As(err, &c) {
		return x.refuse("conflict", c.Error())
	}
	return fail(x.errw, err)
}

// commandEvals is the evals of a unit that are run by commands.
func commandEvals(u *build.Unit) []build.Eval {
	var out []build.Eval
	for _, e := range u.Evals {
		if e.Method == build.ByCommand {
			out = append(out, e)
		}
	}
	return out
}

// running takes the project's lock of the steps that run commands: shared by
// such a step, or alone, to know that none is left. It waits until ctx ends.
func (x *buildStep) running(ctx context.Context, how int) (func(), error) {
	dir := filepath.Join(x.home.Dir, buildsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, x.project.ID+".running"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil // closing releases the lock
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, errors.New("a step of the build is still running commands")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var errStopped = errors.New("the step was stopped")

// runEvals runs the commands of evals on a commit, each eval in a worktree that
// is removed again. The worktrees are this call's alone: a step that was cut
// off and still runs does not share them. When ctx ends, no further command is
// started.
func (x *buildStep) runEvals(ctx context.Context, repo build.Repo, commit string, evals []build.Eval) ([]build.Outcome, error) {
	results := []build.Outcome{}
	if len(evals) == 0 {
		return results, nil
	}
	unlock, err := x.running(ctx, syscall.LOCK_SH)
	if err != nil {
		return nil, err
	}
	defer unlock()
	folder, err := x.folder()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	temp, err := os.MkdirTemp(folder, "check-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)
	dir := filepath.Join(temp, "tree")
	for _, e := range evals {
		if ctx.Err() != nil {
			return nil, errStopped
		}
		// A worktree of its own for each eval: none sees what another wrote.
		if err := repo.AddWorktree(dir, commit); err != nil {
			return nil, err
		}
		results = append(results, build.RunCommands(ctx, dir, e, x.timeout))
		if err := repo.RemoveWorktree(dir); err != nil {
			return nil, err
		}
	}
	if ctx.Err() != nil {
		return nil, errStopped
	}
	return results, nil
}

// check runs the commands of the unit's evals on the work as it would be
// committed, in worktrees that are removed again, so that nothing a command
// writes is committed. It answers the tree it checked.
func (x *buildStep) check(u *build.Unit, repo build.Repo) int {
	ctx, done := signals()
	defer done()
	results, checked := []build.Outcome{}, ""
	if commands := commandEvals(u); len(commands) > 0 {
		tip, err := x.tip(repo)
		if err != nil {
			return fail(x.errw, err)
		}
		if checked, err = repo.Merge(x.base, tip, x.tree); err != nil {
			return x.conflict(err)
		}
		candidate, err := repo.CommitTree(checked, tip, "check")
		if err != nil {
			return fail(x.errw, err)
		}
		if results, err = x.runEvals(ctx, repo, candidate, commands); err != nil {
			return fail(x.errw, err)
		}
	}
	return x.answer(map[string]any{"unit": u.Unit, "tree": x.tree, "checked": checked, "results": results})
}

// outcomes is what settle and commit read.
type outcomes struct {
	Commands []build.Outcome `json:"commands"` // what check answered
	Checked  string          `json:"checked"`  // the tree check ran them on
	Verdicts []build.Outcome `json:"verdicts"` // the judge's
	Given    []string        `json:"given"`    // the files its turns were given
}

func readOutcomes() (outcomes, error) {
	var in outcomes
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return in, fmt.Errorf("read the outcomes: %w", err)
	}
	return in, nil
}

func settled(u *build.Unit, in outcomes) ([]store.Result, bool) {
	results, passed := build.Settle(u.Evals, in.Commands, in.Verdicts)
	if results == nil {
		results = []store.Result{}
	}
	return results, passed
}

func (x *buildStep) settle(u *build.Unit) int {
	in, err := readOutcomes()
	if err != nil {
		return fail(x.errw, err)
	}
	results, passed := settled(u, in)
	return x.answer(map[string]any{"passed": passed, "results": results})
}

// commit adds a unit that passed to the branch, as one commit, or says that it
// is there. The branch moves in one step: there is all of it or nothing. When
// the branch moved since check, the commands run again on what would be
// committed.
func (x *buildStep) commit(u *build.Unit, repo build.Repo) int {
	in, err := readOutcomes()
	if err != nil {
		return fail(x.errw, err)
	}
	ctx, done := signals()
	defer done()
	for rechecked := false; ; rechecked = true {
		candidate, code := x.commitOnce(u, repo, in, rechecked)
		if candidate == "" {
			return code
		}
		if in.Commands, err = x.runEvals(ctx, repo, candidate, commandEvals(u)); err != nil {
			return fail(x.errw, err)
		}
		if in.Checked, err = repo.Tree(candidate); err != nil {
			return fail(x.errw, err)
		}
	}
}

// commitOnce commits and answers, or gives the commit that has to be checked
// first.
func (x *buildStep) commitOnce(u *build.Unit, repo build.Repo, in outcomes, rechecked bool) (string, int) {
	unlock, err := x.home.Lock()
	if err != nil {
		return "", fail(x.errw, err)
	}
	defer unlock()
	tip, err := repo.Branch(x.branch, x.base)
	if err != nil {
		return "", x.refuse("branch", err.Error())
	}
	records, err := repo.Records(tip)
	if err != nil {
		return "", fail(x.errw, err)
	}
	done := func(commit string, already bool, results []store.Result) int {
		return x.answer(map[string]any{"unit": u.Unit, "repository": u.Repository, "branch": x.branch,
			"commit": commit, "already": already, "results": results})
	}
	if r := records[u.ID]; holds(r, u) {
		return "", done(r.Commit, true, r.Results)
	}
	for _, name := range u.Waits {
		w := x.find(name)
		if _, refused := x.repo(w.Repository); refused != nil {
			return "", x.answer(refused)
		}
		if is, err := x.held(w); err != nil {
			return "", fail(x.errw, err)
		} else if !is {
			return "", x.refuse("waits", u.Unit+" requires "+name+", which is not built")
		}
	}
	results, passed := settled(u, in)
	// A unit whose work does not go on the branch: its results say why.
	not := func(kind, why string) int {
		for i := range results {
			if results[i].Status == store.StatusPass {
				results[i].Status, results[i].Detail = store.StatusSkip, "not committed: "+why
			}
		}
		return x.answer(map[string]any{"refused": kind, "why": why, "results": results})
	}
	if !passed {
		if !rechecked {
			return "", x.refuse("failed", u.Unit+" has an eval that does not pass")
		}
		var said []string
		for _, r := range results {
			if r.Status == store.StatusFail {
				said = append(said, r.ID+": "+r.Detail)
			}
		}
		return "", not("merged", "with what others built since, an eval does not pass\n"+strings.Join(said, "\n"))
	}
	tree, err := repo.Merge(x.base, tip, x.tree)
	if err != nil {
		return "", x.conflict(err)
	}
	// A judge's pass is of the tree the judge read, so it is not one of a commit
	// where others changed that code.
	before := records[u.ID].Files
	own, err := repo.Diff(x.base, x.tree)
	if err != nil {
		return "", fail(x.errw, err)
	}
	for name := range own {
		before = append(before, name)
	}
	mine := maps.Clone(records)
	mine[u.ID] = build.Built{Files: before, Read: in.Given}
	changed, err := x.changed(repo, u, mine, x.tree, tree)
	if err != nil {
		return "", fail(x.errw, err)
	}
	for i, r := range results {
		judged := slices.ContainsFunc(u.Evals, func(e build.Eval) bool { return e.ID == r.ID && e.Method == build.ByJudge })
		if changed && judged && r.Status == store.StatusPass {
			results[i] = store.Result{ID: r.ID, Status: store.StatusSkip, Detail: "the code it was judged on changed before it was committed"}
		}
	}
	commit, err := repo.CommitTree(tree, tip, build.Message(u, results, tree, in.Given))
	if err != nil {
		return "", fail(x.errw, err)
	}
	if len(commandEvals(u)) > 0 && tree != in.Checked {
		return commit, ExitOK
	}
	after, err := repo.Records(commit)
	if err != nil {
		return "", fail(x.errw, err)
	}
	for _, other := range x.all {
		if other != u && other.Repository == u.Repository && holds(records[other.ID], other) && len(after[other.ID].Undone) > 0 {
			return "", not("undoes", "it removes or reverts what "+other.Unit+" built: "+strings.Join(after[other.ID].Undone, ", "))
		}
	}
	if err := repo.Move(x.branch, commit, tip); err != nil {
		return "", fail(x.errw, err)
	}
	return "", done(commit, false, results)
}

// A rerun is what a command eval did on the tip of a branch.
type rerun struct {
	at string
	build.Outcome
}

// record loads the results of the build as forma results does; the standard
// input gives what failed or was skipped of the units that were not committed.
// The commands of every unit built before the tip run again on it first.
func (x *buildStep) record() int {
	var in struct {
		Results []build.Outcome `json:"results"`
		Only    []string        `json:"only"` // as plan gave it
	}
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return fail(x.errw, fmt.Errorf("read the failures: %w", err))
	}
	ctx, done := signals()
	defer done()
	ran := map[string]rerun{}
	for _, r := range x.project.Repositories {
		repo, refused := x.repo(r.Name)
		if refused != nil || !slices.ContainsFunc(x.all, func(u *build.Unit) bool { return u.Repository == r.Name }) {
			continue
		}
		tip, err := x.tip(repo)
		if err != nil {
			return fail(x.errw, err)
		}
		records, err := repo.Records(tip)
		if err != nil {
			return fail(x.errw, err)
		}
		var again []build.Eval
		for _, u := range x.all {
			at := records[u.ID]
			if u.Repository != r.Name || !holds(at, u) || at.Commit == tip && !at.Amended || in.Only != nil && !slices.Contains(in.Only, u.Unit) {
				continue
			}
			evals, err := x.evals(u)
			if err != nil {
				return fail(x.errw, err)
			}
			for _, e := range evals {
				if e.Method == build.ByCommand && !slices.ContainsFunc(again, func(o build.Eval) bool { return o.ID == e.ID }) {
					again = append(again, e)
				}
			}
		}
		results, err := x.runEvals(ctx, repo, tip, again)
		if err != nil {
			return fail(x.errw, err)
		}
		for _, o := range results {
			ran[o.ID] = rerun{tip, o}
		}
	}
	unlock, err := x.home.Lock()
	if err != nil {
		return fail(x.errw, err)
	}
	defer unlock()
	answer, err := x.recorded(in.Results, ran)
	if err != nil {
		return fail(x.errw, err)
	}
	return x.answer(answer)
}

// changed reports whether code an eval of u is about differs between two
// commits or trees: a file the judge of u was given, a file u or a unit its evals
// are about owns by its path, or a file any build of one of those wrote. A
// unit with no path may be anywhere in its repository: any file that was there
// and is changed or gone counts for it.
func (x *buildStep) changed(repo build.Repo, u *build.Unit, records map[string]build.Built, from, to string) (bool, error) {
	since, err := repo.Diff(from, to)
	if err != nil || len(since) == 0 {
		return false, err
	}
	for _, file := range records[u.ID].Read {
		if since[file] != "" {
			return true, nil
		}
	}
	about := []string{u.Unit}
	about = append(about, u.Covers...)
	for _, e := range slices.Concat(u.Evals, u.Shared) {
		about = append(about, e.Needs...)
	}
	for _, name := range about {
		w := x.find(name)
		if w.Repository != u.Repository {
			continue
		}
		for file, how := range since {
			if w.Path == "" {
				if how != "A" {
					return true, nil
				}
			} else if build.Owns(x.all, w, file) {
				return true, nil
			}
		}
		for _, file := range records[w.ID].Files {
			if since[file] != "" {
				return true, nil
			}
		}
	}
	return false, nil
}

// recorded loads the results. A pass comes only from a commit that is there,
// and holds only for the code at the tip: a command's that ran there, a
// judge's while what it judged is unchanged. The caller holds the home's lock.
func (x *buildStep) recorded(failures []build.Outcome, ran map[string]rerun) (map[string]any, error) {
	type state struct {
		repo    build.Repo
		tip     string
		records map[string]build.Built
	}
	found := map[string]store.Result{}
	// An accept line can have a result from several units: a fail says most,
	// then a pass.
	rank := map[string]int{store.StatusSkip: 1, store.StatusPass: 2, store.StatusFail: 3}
	states := map[string]*state{}
	built, broken := []string{}, []string{}
	for _, u := range x.all {
		s, read := states[u.Repository]
		if !read {
			if repo, refused := x.repo(u.Repository); refused == nil {
				tip, err := x.tip(repo)
				if err != nil {
					return nil, err
				}
				records, err := repo.Records(tip)
				if err != nil {
					return nil, err
				}
				s = &state{repo, tip, records}
			}
			states[u.Repository] = s
		}
		if s == nil || !holds(s.records[u.ID], u) {
			continue
		}
		r := s.records[u.ID]
		built = append(built, u.Unit)
		stale, err := x.changed(s.repo, u, s.records, r.Commit, s.tip)
		if err != nil {
			return nil, err
		}
		evals, err := x.evals(u)
		if err != nil {
			return nil, err
		}
		for _, result := range r.Results {
			i := slices.IndexFunc(evals, func(e build.Eval) bool { return e.ID == result.ID })
			if i < 0 {
				continue
			}
			o, again := ran[result.ID]
			switch {
			case evals[i].Method == build.NotRun:
				result.Status, result.Detail = store.StatusSkip, evals[i].Why
			case evals[i].Method == build.ByCommand && again && o.at == s.tip:
				// Also one that was skipped when the unit was committed.
				result.Status, result.Detail = o.Status, o.Detail
				if o.Status != store.StatusPass {
					why, _, _ := strings.Cut(o.Detail, "\n")
					broken = append(broken, fmt.Sprintf("On the final code an eval of %s does not pass: %s: %s", u.Unit, result.ID, why))
				}
			case result.Status != store.StatusPass:
			case r.Amended && evals[i].Method == build.ByJudge:
				result.Status, result.Detail = store.StatusSkip, "its commit was changed after the build"
			case evals[i].Method == build.ByJudge && stale:
				result.Status, result.Detail = store.StatusSkip, "the code it was judged on has changed since"
			case evals[i].Method == build.ByCommand && (r.Commit != s.tip || r.Amended):
				result.Status, result.Detail = store.StatusSkip, "not run again on the code of the branch"
			}
			if rank[result.Status] > rank[found[result.ID].Status] {
				found[result.ID] = result
			}
		}
	}
	for _, o := range failures {
		if (o.Status == store.StatusFail || o.Status == store.StatusSkip) && rank[found[o.ID].Status] != rank[store.StatusPass] &&
			rank[o.Status] > rank[found[o.ID].Status] {
			found[o.ID] = store.Result{ID: o.ID, Status: o.Status, Detail: o.Detail, Measured: o.Measured}
		}
	}
	p, err := openGraphProject(x.project.Dir)
	if err != nil {
		return nil, err
	}
	// What was loaded before of this graph stays, except a pass of an earlier
	// build: the commit it was of may be gone. A result of an eval that no build
	// can run is always another runner's, and only a new load replaces it.
	never := map[string]bool{}
	for _, u := range x.all {
		for _, e := range u.Evals {
			never[e.ID] = e.Method == build.NotRun
		}
	}
	if data, err := os.ReadFile(p.resultsPath()); err == nil {
		if old, _ := store.ParseResults(data); old != nil && old.Graph == x.snap.Built {
			for _, r := range old.Results {
				if never[r.ID] && r.Status != store.StatusSkip {
					found[r.ID] = r
				} else if _, ok := found[r.ID]; !ok && (old.Runner != buildRunner || r.Status != store.StatusPass) {
					found[r.ID] = r
				}
			}
		}
	}
	others, err := x.unowned()
	if err != nil {
		return nil, err
	}
	for _, e := range others {
		if _, ok := found[e.ID]; !ok {
			found[e.ID] = store.Result{ID: e.ID, Status: store.StatusSkip, Detail: "its node is no unit, so no build runs it"}
		}
	}
	// Said over any other reason for a skip: building does not mend it.
	for _, u := range x.all {
		for _, e := range u.Evals {
			if r, ok := found[e.ID]; e.Why == build.Apart && (!ok || r.Status == store.StatusSkip) {
				found[e.ID] = store.Result{ID: e.ID, Status: store.StatusSkip, Detail: build.Apart}
			}
		}
	}
	results := &store.Results{Forma: store.ResultsKind, Version: store.FormatVersion, Graph: x.snap.Built, Runner: buildRunner, Results: []store.Result{}}
	counts := map[string]int{store.StatusPass: 0, store.StatusFail: 0, store.StatusSkip: 0}
	for _, e := range x.snap.Evals {
		if r, ok := found[e.ID]; ok {
			results.Results = append(results.Results, r)
			counts[r.Status]++
		}
	}
	if err := p.loadResults(x.snap, results); err != nil {
		return nil, err
	}
	return map[string]any{"loaded": len(results.Results), "pass": counts[store.StatusPass],
		"fail": counts[store.StatusFail], "skip": counts[store.StatusSkip], "built": built, "broken": broken}, nil
}

// clean removes the worktrees of the build. The branch and its commits stay.
func (x *buildStep) clean() int {
	unlock, err := x.home.Lock()
	if err != nil {
		return fail(x.errw, err)
	}
	defer unlock()
	removed, err := x.cleaned()
	if err != nil {
		return fail(x.errw, err)
	}
	return x.answer(map[string]any{"removed": removed})
}

// cleaned removes the worktrees under the build's folder. The caller holds the
// home's lock.
func (x *buildStep) cleaned() ([]string, error) {
	folder, err := x.folder()
	if err != nil {
		return nil, err
	}
	removed := []string{}
	for _, r := range x.project.Repositories {
		if r.Path == "" {
			continue
		}
		repo := build.Repo{Dir: r.Path}
		worktrees, err := repo.Worktrees()
		if err != nil {
			return nil, err
		}
		for _, w := range worktrees {
			if w.Main || w.Branch != "" || !strings.HasPrefix(w.Path, folder+string(filepath.Separator)) {
				continue
			}
			if err := repo.RemoveWorktree(w.Path); err != nil {
				return nil, err
			}
			removed = append(removed, w.Path)
		}
	}
	return removed, os.RemoveAll(folder)
}
