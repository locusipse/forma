package cli

// forma repair, forma catch-up and forma project onboard start their workflow
// in Centurion, or join the active one, and show it. A run is told the program
// and a folder of the home, and is granted those.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/folder"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/loops"
)

// A turn of these workflows costs at most turnUSD, and each asks a model at
// most workTurns times for one thing.
const (
	workTurns = 3
	turnUSD   = 1.0
)

var repairCommand = runCommand{
	word: "repair", a: "A repair", noun: "Repair", workflow: loops.Repair, named: "--project ", blanks: true,
	lasts:    "It ends a day after it started, time at a prompt included; what you approved stays.",
	stopped:  "What you approved stays.",
	steps:    map[string]string{"read": "reading the links", "propose": "a model proposes", "check": "checking", "apply": "repairing"},
	progress: "a model is working on a broken link",
}

var catchUpCommand = runCommand{
	word: "catch-up", a: "A catch-up", noun: "Catch-up", workflow: loops.CatchUp, named: "--project ", blanks: true,
	lasts:    "It ends a day after it started, time at a prompt included; what you approved stays.",
	stopped:  "What you approved stays.",
	steps:    map[string]string{"read": "reading what changed", "draft": "a model drafts", "check": "checking", "apply": "bringing it forward"},
	progress: "a model is drafting the fixes",
}

var onboardCommand = runCommand{
	word: "project onboard", a: "An onboarding", noun: "Onboarding", workflow: loops.Onboard, blanks: true,
	lasts:    "It ends a day after it started, time at a prompt included; what you approved stays.",
	stopped:  "What was made stays.",
	steps:    map[string]string{"read": "reading the repositories", "propose": "a model proposes the projects", "check": "checking", "select": "reading your choice", "apply": "making the projects"},
	progress: "a model is grouping the repositories",
}

type workResult struct {
	Summary string  `json:"summary"`
	Cost    float64 `json:"cost_usd"`
	turnFacts
}

func workWords(noun string) func(etui.State, centurion.Info) (string, string) {
	return func(state etui.State, info centurion.Info) (string, string) {
		if why, ended := endedEarly(noun, state, info); ended {
			return "", why
		}
		var result workResult
		if !resultOf(info, &result, func(r workResult) bool { return r.Summary != "" }) {
			return noun + " ended: " + string(info.Result), ""
		}
		return result.Summary + "\n" + costLine(result.Cost, result.Unknown, 0), ""
	}
}

// A workRun is what one command line asks of the run.
type workRun struct {
	runID  string // --run
	stop   bool   // --stop
	capped bool   // --max-cost was given
}

// A workSubject is what a run is about. Its ID is what an active run is found
// by: it is the input's "project".
type workSubject struct {
	ID, Name string
	// Projects, of a run that may be of several: a run of any of them is found.
	Projects []string
}

// prepared is the input of a run that is about to start, or an exit code when
// there is none to start.
type prepared func(h project.Home) (input map[string]any, done bool, code int)

// runWork starts or joins the run of a subject and shows it.
func (r runCommand) runWork(asked workRun, subject func(h project.Home) (workSubject, int), prepare prepared, out, errw io.Writer) int {
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	ctx, done := signals()
	defer done()
	c, code := r.find(errw)
	if code != ExitOK {
		return code
	}
	show := func(run shownRun) int { return r.show(ctx, c, run, workWords(r.noun), out, errw) }
	if asked.runID != "" {
		return show(shownRun{id: asked.runID})
	}
	s, code := subject(h)
	if code != ExitOK {
		return code
	}
	p := project.Project{ID: s.ID, Name: s.Name}
	if !asked.stop {
		if code := r.ready(ctx, c, h, errw); code != ExitOK {
			return code
		}
	}
	conn, err := c.Connect(ctx)
	if err != nil {
		return r.centurionFailed(errw, c, err)
	}
	defer conn.Close()
	r.covers = s.Projects
	r.nameOf = func(id string) string {
		if p, err := h.Get(id); err == nil {
			return p.Name
		}
		return id
	}
	if asked.stop {
		return r.stop(ctx, c, conn, p, out, errw)
	}
	active, err := r.active(ctx, conn, p.ID)
	if err != nil {
		return r.centurionFailed(errw, c, err)
	}
	var input map[string]any
	if len(active) == 0 || r.covers != nil && !r.holdsAll(active[0]) {
		var finished bool
		if input, finished, code = prepare(h); finished || code != ExitOK {
			return code
		}
		if err := stepInput(h, input); err != nil {
			return fail(errw, err)
		}
		input["project"] = s.ID
		// What has something to do is what a run must be of.
		if projects, ok := input["projects"].([]string); ok {
			r.covers = projects
		}
	} else {
		r.before = func() (bool, int) {
			fmt.Fprintf(errw, "forma: the %s that was active has ended; run the command again\n", r.word)
			return true, ExitProblems
		}
	}
	run, joined, code := r.joinOrStart(ctx, c, conn, h, p, input, errw)
	if code != ExitOK || run.id == "" {
		return code
	}
	if joined {
		fmt.Fprintf(out, "%s of %s is already active: joining it.\n", r.a, s.Name)
		if asked.capped {
			fmt.Fprintln(out, "It keeps the options it was started with, its limit of cost too.")
		}
	}
	conn.Close()
	return show(run)
}

// stepInput adds what every step of these workflows is run with: the program,
// the folder it runs in and the few settings a step's empty home lacks.
func stepInput(h project.Home, input map[string]any) error {
	program, err := programPath()
	if err != nil {
		return err
	}
	dir := filepath.Join(resolveExisting(h.Dir), workFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	env := map[string]string{}
	for _, name := range []string{"PATH", "TMPDIR", "PLANAR_HOME", project.PlanarVariable} {
		if v, ok := os.LookupEnv(name); ok {
			env[name] = v
		}
	}
	if env["PLANAR_HOME"] == "" {
		u, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		env["PLANAR_HOME"] = filepath.Join(u, ".planar")
	}
	input["forma"], input["work"], input["env"] = program, dir, env
	return nil
}

// identities gives a run the person's git settings of each folder it commits
// in, and refuses one where git cannot commit.
func identities(input map[string]any, folders ...string) error {
	users := map[string]project.GitUser{}
	for _, dir := range folders {
		if err := project.CanCommit(dir); err != nil {
			return err
		}
		users[dir] = project.ReadGitUser(dir)
	}
	return giveInInput(input, users)
}

// maxCostOf is --max-cost, at most most; unset it is unset.
func maxCostOf(flag, unset, most float64, given bool) float64 {
	if !given {
		return unset
	}
	return math.Min(flag, most)
}

// workFlags are the flags the three commands share.
// A workSet is the flags of one of the three commands.
type workSet struct {
	*flag.FlagSet
	asked workRun
	cost  float64
}

func workFlags(name, args string, errw io.Writer) (set *workSet) {
	set = &workSet{FlagSet: newFlags(name, args, errw)}
	set.StringVar(&set.asked.runID, "run", "", "show the run with this ID, also one that has ended")
	set.BoolVar(&set.asked.stop, "stop", false, "stop the active run; what was approved stays")
	set.Float64Var(&set.cost, "max-cost", 0, "the most the run may spend on model turns, in USD")
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nRun it again to come back to an active run. "+loopExits)
	}
	return set
}

func costGiven(set *workSet) (given bool) {
	set.Visit(func(f *flag.Flag) { given = given || f.Name == "max-cost" })
	return given
}

// noLimit refuses a --max-cost that is no amount to stop at: what is not a
// number, has no end or is under the least a run can be given. It is asked
// before anything else is, so that no command takes one.
func (s *workSet) noLimit(errw io.Writer) bool {
	if !costGiven(s) || s.cost >= folder.LeastUSD && !math.IsInf(s.cost, 1) {
		return false
	}
	fmt.Fprintf(errw, "forma: --max-cost takes US dollars, at least %.2f\n", folder.LeastUSD)
	return true
}

func say(w io.Writer, notes []string) {
	for _, n := range notes {
		fmt.Fprintln(w, "forma:", n)
	}
}

func runRepair(args []string, out, errw io.Writer) int {
	set := workFlags("repair", "", errw)
	named := projectFlag(set.FlagSet)
	all := set.Bool("all", false, "repair the links of every project")
	pos, code, ok := parse(set.FlagSet, args)
	if !ok {
		return code
	}
	if set.noLimit(errw) {
		return ExitUsage
	}
	given := costGiven(set)
	set.asked.capped = given
	if len(pos) > 0 || *all && *named != "" || set.asked.runID != "" && (*named != "" || *all || set.asked.stop) {
		set.Usage()
		return ExitUsage
	}
	var refs, names []string
	subject := func(h project.Home) (workSubject, int) {
		if *all {
			projects, problems, err := h.List()
			if err != nil {
				return workSubject{}, fail(errw, err)
			}
			reportBroken(errw, problems)
			for _, p := range projects {
				refs, names = append(refs, p.ID), append(names, p.Name)
			}
		} else {
			_, ref, code := linkProject(*named, errw)
			if code != ExitOK {
				return workSubject{}, code
			}
			p, err := h.Get(ref)
			if err != nil {
				return workSubject{}, refuse(errw, err)
			}
			refs, names = []string{p.ID}, []string{p.Name}
		}
		ids := slices.Sorted(slices.Values(refs))
		return workSubject{ID: "repair:" + strings.Join(ids, ","), Name: strings.Join(names, ", "), Projects: ids}, ExitOK
	}
	prepare := func(h project.Home) (map[string]any, bool, int) {
		if len(refs) == 0 {
			fmt.Fprintln(out, "There is no project; nothing was changed.")
			return nil, true, ExitOK
		}
		// A change that was cut short leaves a link that does not look broken.
		var sound []string
		for _, ref := range refs {
			p, err := h.Get(ref)
			if err == nil {
				var note string
				note, err = h.RecoverDir(p.Dir)
				if note != "" {
					say(errw, []string{note})
				}
			}
			switch {
			case err != nil && len(refs) == 1:
				return nil, false, fail(errw, err)
			case err != nil: // the others are repaired
				say(errw, []string{err.Error()})
				continue
			}
			sound = append(sound, ref)
		}
		stuck := len(sound) < len(refs)
		found, err := brokenLinks(h, sound)
		if err != nil {
			return nil, false, fail(errw, err)
		}
		say(errw, found.Notes)
		where := strings.Join(found.Names, ", ")
		if len(found.Cards) == 0 {
			if stuck || found.Found > 0 || len(found.Notes) > 0 {
				fmt.Fprintln(errw, "forma: nothing can be repaired now, and nothing was changed")
				return nil, true, ExitProblems
			}
			fmt.Fprintf(out, "No link is broken in %s; nothing was changed.\n", where)
			return nil, true, ExitOK
		}
		most := len(found.Cards) * workTurns
		total := maxCostOf(set.cost, float64(most)*turnUSD, float64(most)*turnUSD, given)
		var projects, folders []string
		for _, card := range found.Cards {
			if !slices.Contains(projects, card.Project.ID) {
				projects, folders = append(projects, card.Project.ID), append(folders, card.Project.Folder)
			}
		}
		slices.Sort(projects)
		input := map[string]any{"projects": projects, "max_cost_usd": total}
		// A repair commits in each.
		if err := identities(input, folders...); err != nil {
			return nil, false, fail(errw, err)
		}
		fmt.Fprintf(out, "Links to repair in %s: %d. At most %d model turns, and %.2f USD in all (--max-cost lowers it).\n",
			where, len(found.Cards), most, total)
		return input, false, ExitOK
	}
	return repairCommand.runWork(set.asked, subject, prepare, out, errw)
}

func runCatchUp(args []string, out, errw io.Writer) int {
	set := workFlags("catch-up", "", errw)
	named := projectFlag(set.FlagSet)
	pos, code, ok := parse(set.FlagSet, args)
	if !ok {
		return code
	}
	if set.noLimit(errw) {
		return ExitUsage
	}
	given := costGiven(set)
	set.asked.capped = given
	if len(pos) > 0 || set.asked.runID != "" && (*named != "" || set.asked.stop) {
		set.Usage()
		return ExitUsage
	}
	var p project.Project
	subject := func(h project.Home) (workSubject, int) {
		_, ref, code := linkProject(*named, errw)
		if code != ExitOK {
			return workSubject{}, code
		}
		var err error
		if p, err = h.Get(ref); err != nil {
			return workSubject{}, refuse(errw, err)
		}
		return workSubject{ID: p.ID, Name: p.Name}, ExitOK
	}
	prepare := func(h project.Home) (map[string]any, bool, int) {
		// Before anything is called up to date: a change that was cut short may
		// have moved a record without its fixes.
		note, err := h.RecoverDir(p.Dir)
		if note != "" {
			say(errw, []string{note})
		}
		if err != nil {
			return nil, false, fail(errw, err)
		}
		behind, err := behindLinks(h, p.ID)
		if err != nil {
			return nil, false, fail(errw, err)
		}
		say(errw, behind.Notes)
		if len(behind.Links) == 0 {
			if behind.Stuck > 0 {
				fmt.Fprintln(errw, "forma: nothing can be brought forward now, and nothing was changed")
				return nil, true, ExitProblems
			}
			fmt.Fprintf(out, "No pinned link of %s is behind; nothing was changed.\n", p.Name)
			return nil, true, ExitOK
		}
		bound := 0.0
		if behind.touched() {
			bound = workTurns * turnUSD
		}
		total := maxCostOf(set.cost, bound, max(bound, folder.LeastUSD), given)
		input := map[string]any{"max_cost_usd": total}
		if err := identities(input, p.Dir); err != nil {
			return nil, false, fail(errw, err)
		}
		fmt.Fprintf(out, "Pinned links of %s behind: %d.\n", p.Name, len(behind.Links))
		if behind.touched() {
			fmt.Fprintf(out, "At most %d model turns, and %.2f USD in all (--max-cost lowers it).\n", workTurns, total)
		} else {
			input["max_cost_usd"] = 0
			fmt.Fprintln(out, "No change reaches anything the project uses: no model is called.")
		}
		return input, false, ExitOK
	}
	return catchUpCommand.runWork(set.asked, subject, prepare, out, errw)
}

func runProjectOnboard(args []string, out, errw io.Writer) int {
	set := workFlags("project onboard", "[folder]", errw)
	pos, code, ok := parse(set.FlagSet, args)
	if !ok {
		return code
	}
	if set.noLimit(errw) {
		return ExitUsage
	}
	given := costGiven(set)
	set.asked.capped = given
	if len(pos) > 1 || set.asked.runID != "" && (len(pos) > 0 || set.asked.stop) {
		set.Usage()
		return ExitUsage
	}
	limit := maxCostOf(set.cost, folder.DefaultMaxUSD, folder.MostMaxUSD, given)
	dir := "."
	if len(pos) == 1 {
		dir = pos[0]
	}
	if set.asked.runID != "" {
		return onboardCommand.runWork(set.asked, nil, nil, out, errw)
	}
	dir, err := filepath.Abs(dir)
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		return fail(errw, fmt.Errorf("find the folder: %w", err))
	}
	// What was done for it is kept and locked by its path: one spelling of it.
	dir = project.Canonical(dir)
	if _, err := project.ReadGit(context.Background(), dir, nil, "rev-parse", "--git-dir"); err == nil {
		fmt.Fprintf(errw, "forma: %s is in a git repository: %s opens its project. Name a folder that holds repositories\n", dir, formaRun("."))
		return ExitProblems
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	facts, err := folderFacts(h, dir)
	if err != nil {
		return fail(errw, err)
	}
	tellNotTakenUp(h, dir, errw)
	ofFolder := onboardCommand
	ofFolder.folder = dir
	// Nothing to propose: no run is started, and Centurion is not needed.
	if !set.asked.stop && len(facts.Repositories) > 0 && len(facts.New()) == 0 && !stillActive(h, dir) {
		return onboarded(h, facts, limit, given, out, errw)
	}
	var before onboarding
	subject := func(h project.Home) (workSubject, int) {
		var err error
		if before, err = loadOnboarding(h, dir); err != nil {
			return workSubject{}, fail(errw, err)
		}
		return workSubject{ID: dir, Name: dir}, ExitOK
	}
	// Set when the run that was to be joined had ended, and all was told here.
	told := false
	prepare := func(h project.Home) (map[string]any, bool, int) {
		if len(facts.Repositories) > 0 && len(facts.New()) == 0 {
			told = true
			return nil, true, onboarded(h, facts, limit, given, out, errw)
		}
		if len(facts.Repositories) == 0 {
			say(errw, facts.Skipped)
			fmt.Fprintln(errw, "forma: this folder holds no git repository that is looked at; nothing was changed")
			return nil, true, ExitProblems
		}
		input := map[string]any{"folder": dir, "folder_id": folderID(dir), "max_cost_usd": limit}
		// New projects are folders below the home, and are committed there.
		if err := os.MkdirAll(h.Dir, 0o755); err != nil {
			return nil, false, fail(errw, err)
		}
		user := project.ReadGitUser(dir)
		if user.AuthorName == "" || user.CommitterName == "" {
			return nil, false, fail(errw, fmt.Errorf("git has no identity to commit with: set user.name and user.email"))
		}
		if err := project.CheckBranch(user.DefaultBranch); err != nil {
			return nil, false, fail(errw, err)
		}
		// A project that gains a repository is committed as its own folder says.
		// What a folder below the home has as the home does is not passed on
		// again: a step takes the home's for it, and an argument has a limit.
		home := resolveExisting(h.Dir)
		users := map[string]project.GitUser{home: user}
		for _, p := range facts.Projects {
			own, at := project.ReadGitUser(p.Dir), resolveExisting(p.Dir)
			below := strings.HasPrefix(at, home+string(filepath.Separator))
			if own.AuthorName != "" && own.CommitterName != "" && (own != user || !below) {
				users[at] = own
			}
		}
		if err := giveInInput(input, users); err != nil {
			return nil, false, fail(errw, err)
		}
		fmt.Fprintf(out, "At most %d model turns to propose projects, each at most %.2f USD, and %.2f USD in all with the extractions you choose (--max-cost sets it).\n",
			workTurns, math.Min(turnUSD, limit), limit)
		return input, false, ExitOK
	}
	code = ofFolder.runWork(set.asked, subject, prepare, out, errw)
	if code != ExitOK || set.asked.stop || told {
		return code
	}
	after, err := loadOnboarding(h, dir)
	if err != nil {
		return fail(errw, err)
	}
	if after.Applied == before.Applied {
		return code // no plan was carried out: the run goes on, or changed nothing
	}
	return extractChosen(h, dir, limit, given, out, errw)
}

// stillActive reports whether a run of the folder is carrying its plan out: it
// is joined, as it holds what it makes. Nothing is started to find out.
func stillActive(h project.Home, dir string) bool {
	record, err := loadOnboarding(h, dir)
	if err != nil || record.Asked == "" || record.Done {
		return false
	}
	c, err := findCenturion()
	if err != nil {
		return false
	}
	ctx, done := signals()
	defer done()
	conn, err := c.Join(ctx)
	if err != nil {
		return false
	}
	defer conn.Close()
	of := onboardCommand
	of.folder = dir
	active, err := of.active(ctx, conn, dir)
	return err == nil && len(active) > 0
}

// onboarded is what there is to do where every repository is in a project: no
// run is started, and what an approved plan left undone is done.
func onboarded(h project.Home, facts *folder.Facts, limit float64, given bool, out, errw io.Writer) int {
	unlock, err := onboardLock(h, facts.Folder, "lock", true)
	if err != nil {
		return fail(errw, err)
	}
	defer unlock()
	record, err := loadOnboarding(h, facts.Folder)
	if err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "Every repository in %s is already in a project; no model is called.\n", inQuotes(facts.Folder))
	in := map[string][]string{}
	var order []string
	for _, r := range facts.Repositories {
		name := r.Held.Name
		if in[name] == nil {
			order = append(order, name)
		}
		in[name] = append(in[name], inQuotes(r.Path))
	}
	for _, name := range order {
		fmt.Fprintf(out, "%s: %s\n", inQuotes(name), strings.Join(in[name], ", "))
	}
	for _, s := range facts.Skipped {
		fmt.Fprintln(out, s)
	}
	if record.Asked != "" && !record.Done {
		fmt.Fprintln(errw, "forma: carrying out the rest of the approved plan")
		done, err := carryOut(h, &record, 0, errw)
		if err != nil {
			return fail(errw, err)
		}
		fmt.Fprintln(out, done.Summary)
	}
	unlock()
	return extractChosen(h, facts.Folder, limit, given, out, errw)
}

// Tests stand in for the terminal and the extraction.
var (
	extractionTerminal = onTerminal
	runExtraction      = func(args []string, out, errw io.Writer) int { return Run(args, out, errw) }
)

// extractChosen starts the chosen extractions in this terminal, one after
// another, or says which commands start them.
func extractChosen(h project.Home, dir string, limit float64, capped bool, out, errw io.Writer) int {
	// An extraction ends itself on a stop; no other is started after one.
	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(stopped)
	// One command at a time runs those of a folder.
	running, err := onboardLock(h, dir, "extract", false)
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			fmt.Fprintln(errw, "forma: another command is running the extractions of this folder")
			return ExitOK
		}
		return fail(errw, err)
	}
	defer running()
	// The record is changed under the lock of what changes it.
	change := func(do func(r *onboarding) bool) (onboarding, error) {
		unlock, err := onboardLock(h, dir, "lock", true)
		if err != nil {
			return onboarding{}, err
		}
		defer unlock()
		record, err := loadOnboarding(h, dir)
		if err != nil || !do(&record) {
			return record, err
		}
		return record, record.save(h)
	}
	var lowered []string
	record, err := change(func(r *onboarding) bool {
		if !capped {
			return false
		}
		if r.Extract, lowered = fitShares(r.Extract, limit); lowered == nil {
			return false
		}
		// A plan carried out again keeps the lower limit.
		r.Choice.Max = math.Min(r.Choice.Max, r.Spent+limit)
		return true
	})
	if err != nil {
		return fail(errw, err)
	}
	for _, s := range lowered {
		fmt.Fprintln(out, s)
	}
	var pending []chosenExtraction
	total := 0.0
	for _, e := range record.Extract {
		switch {
		case e.State == extractStarted:
			fmt.Fprintf(errw, "forma: the extraction of %s was started before; to come back to it: %s\n", inQuotes(e.Name), formaRun("extract "+e.ID))
		case e.ID == "":
			fmt.Fprintf(errw, "forma: %s stays chosen for extraction and is not made yet; run %s again\n", inQuotes(e.Name), formaRun("project onboard"))
		default:
			pending, total = append(pending, e), total+e.USD
		}
	}
	if len(pending) == 0 {
		return ExitOK
	}
	fmt.Fprintf(out, "Still to be extracted: %d, at most %.2f USD in all (--max-cost lowers it).\n", len(pending), total)
	if !extractionTerminal(out) {
		fmt.Fprintln(out, "To extract what was chosen, run each of these in a terminal:")
		for _, e := range pending {
			fmt.Fprintln(out, "  "+formaRun(strings.Join(e.args(), " ")))
		}
		return ExitOK
	}
	failed := 0
	for _, e := range pending {
		select {
		case <-stopped:
			fmt.Fprintln(errw, "forma: stopped; no other extraction was started. "+formaRun("project onboard")+" goes on with what is left")
			return ExitProblems
		default:
		}
		id := e.ID
		found := false
		if _, err := change(func(r *onboarding) bool {
			i := slices.IndexFunc(r.Extract, func(x chosenExtraction) bool { return x.ID == id && x.State == extractPending })
			if found = i >= 0; found {
				r.Extract[i].State, r.Ran = extractStarted, append(r.Ran, id)
			}
			return found
		}); err != nil {
			return fail(errw, err)
		}
		if !found {
			continue
		}
		fmt.Fprintf(out, "Extracting %s, with at most %.2f USD.\n", inQuotes(e.Name), e.USD)
		code := runExtraction(e.args(), out, errw)
		if _, err := change(func(r *onboarding) bool {
			i := slices.IndexFunc(r.Extract, func(x chosenExtraction) bool { return x.ID == id && x.State == extractStarted })
			switch {
			case i < 0:
				return false
			case code == ExitUnavailable: // it spent nothing and stays chosen
				r.Extract[i].State = extractPending
				r.Ran = slices.DeleteFunc(r.Ran, func(x string) bool { return x == id })
			default:
				r.Extract = slices.Delete(r.Extract, i, i+1)
			}
			return true
		}); err != nil {
			return fail(errw, err)
		}
		switch code {
		case ExitUnavailable:
			fmt.Fprintf(errw, "forma: %s cannot run here; run %s again once it can\n", formaRun("extract"), formaRun("project onboard"))
			return ExitUnavailable
		case ExitWaiting:
			fmt.Fprintf(out, "The extraction of %s waits for an answer.\n", inQuotes(e.Name))
		case ExitOK:
		default:
			failed++
			fmt.Fprintf(errw, "forma: the extraction of %s did not end well; to try again: %s\n", inQuotes(e.Name), formaRun("extract "+id))
		}
	}
	if failed > 0 {
		fmt.Fprintf(errw, "forma: %d extractions did not end well\n", failed)
		return ExitProblems
	}
	return ExitOK
}
