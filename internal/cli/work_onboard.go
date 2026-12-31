package cli

// forma project onboard: what its steps read, check and make. What was
// approved and chosen for a folder is kept in the home, so that a plan that
// was not carried out whole is finished later, and each chosen extraction is
// started once.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/folder"
	"github.com/locusipse/forma/internal/project"
)

// onboardStepLasts is how long one call of onboard-apply starts further work:
// a step is given five minutes.
const onboardStepLasts = 3 * time.Minute

// The states of a chosen extraction.
const (
	extractPending = "pending"
	extractStarted = "started"
)

type chosenExtraction struct {
	Name string `json:"name"`
	ID   string `json:"id"` // "" until the project is made
	// Dirs are, until then, the repositories that tell which project it is.
	Dirs  []string `json:"dirs,omitempty"`
	USD   float64  `json:"max_cost_usd"`
	State string   `json:"state"`
}

// args are those of the forma command that runs the extraction.
func (e chosenExtraction) args() []string {
	return []string{"extract", "--max-cost", strconv.FormatFloat(e.USD, 'f', 2, 64), e.ID}
}

// An onboarding is what was approved for a folder and how far it came.
type onboarding struct {
	Folder string `json:"folder"`
	// FolderID is the folder it was approved for, or "" of an earlier Forma.
	FolderID string        `json:"folder_id,omitempty"`
	Asked    string        `json:"asked"` // names what was approved
	Plan     folder.Plan   `json:"plan"`
	Choice   folder.Choice `json:"choice"`
	// Done says that the whole plan was carried out, as far as it can be.
	Done    bool               `json:"done"`
	Extract []chosenExtraction `json:"extract"`
	// Ran are the projects whose extraction was started for this plan: the
	// plan starts none twice.
	Ran []string `json:"ran"`
	// Applied counts the times a plan was carried out whole.
	Applied int `json:"applied"`
	// Spent is what proposing the plan cost, of the choice's limit.
	Spent float64 `json:"spent_usd"`
}

func onboardFile(h project.Home, dir string) string {
	return filepath.Join(h.Dir, "onboard", digest(dir)+".json")
}

// loadOnboarding is what was done for the folder at dir. What the home keeps for
// another folder that was at that path is left out.
func loadOnboarding(h project.Home, dir string) (onboarding, error) {
	r, err := readOnboarding(h, dir)
	if err == nil && !r.of(dir) {
		r = onboarding{Folder: dir}
	}
	return r, err
}

// of reports whether the record is of the folder that is at dir now.
func (r onboarding) of(dir string) bool {
	now := folderID(dir)
	return r.FolderID == "" || now == "" || r.FolderID == now
}

// readOnboarding is what the home keeps under the path dir.
func readOnboarding(h project.Home, dir string) (onboarding, error) {
	r := onboarding{Folder: dir}
	data, err := os.ReadFile(onboardFile(h, dir))
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if err != nil {
		return onboarding{Folder: dir}, fmt.Errorf("read what was done for %s: %w", dir, err)
	}
	return r, nil
}

func (r onboarding) save(h project.Home) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return atomicfile.Write(onboardFile(h, r.Folder), data)
}

// onboardLock locks what the home keeps of one folder, as name, and waits for
// it unless told not to.
func onboardLock(h project.Home, dir, name string, wait bool) (unlock func(), err error) {
	return lockFile(strings.TrimSuffix(onboardFile(h, dir), ".json")+"."+name, wait)
}

// lockFile takes the lock of a file, which it makes, and returns the function
// that releases it.
func lockFile(file string, wait bool) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	for {
		if err = syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func folderFacts(h project.Home, dir string) (*folder.Facts, error) {
	projects, _, err := h.List()
	if err != nil {
		return nil, err
	}
	return folder.Read(context.Background(), dir, projects)
}

// proposalOf is the plan that a model's reply asks for: what one run does not
// take is left.
func proposalOf(f *folder.Facts, reply folder.Proposal) folder.Proposal {
	taken, _ := f.Taken()
	reply.Digest, reply.Leave = "", nil
	for _, r := range f.New() {
		if !slices.Contains(taken, r) {
			reply.Leave = append(reply.Leave, r.Path)
		}
	}
	return reply
}

type onboardReadAnswer struct {
	// Nothing says why there is nothing to propose.
	Nothing string `json:"nothing,omitempty"`
	Digest  string `json:"digest"`
	Task    string `json:"task"`
	// Resume is the rest of a plan that was approved and not carried out
	// whole: it is shown again with no model turn.
	Resume *folder.Proposal `json:"resume,omitempty"`
	Notes  []string         `json:"notes"`
}

func onboardRead(h project.Home, x struct {
	Folder   string `json:"folder"`
	FolderID string `json:"folder_id"`
}) (onboardReadAnswer, error) {
	var out onboardReadAnswer
	// What a plan of this folder still makes is waited for: what is read
	// before its end is stale once the person has answered.
	unlock, err := onboardLock(h, x.Folder, "lock", true)
	if err != nil {
		return out, err
	}
	defer unlock()
	// After the wait: the folder can have been replaced in it.
	if err := sameFolder(x.Folder, x.FolderID); err != nil {
		return out, err
	}
	f, err := folderFacts(h, x.Folder)
	if err != nil {
		return out, err
	}
	task, notes := f.Task()
	out = onboardReadAnswer{Digest: f.Digest(), Task: task, Notes: append(append([]string{}, f.Skipped...), notes...)}
	if len(f.New()) == 0 {
		out.Nothing, out.Task = "every repository is already in a project", ""
		return out, nil
	}
	record, err := loadOnboarding(h, x.Folder)
	if err != nil {
		return out, err
	}
	out.Resume = resumeOf(f, record)
	return out, nil
}

// resumeOf is the reply that carries out the rest of a recorded plan, or nil
// when the plan does not cover every repository that is in no project.
func resumeOf(f *folder.Facts, record onboarding) *folder.Proposal {
	if record.Asked == "" || record.Done {
		return nil
	}
	taken, _ := f.Taken()
	want := map[string]bool{}
	for _, r := range taken {
		want[r.Path] = true
	}
	reply := folder.Proposal{Projects: []folder.Proposed{}, Requires: []folder.Judged{}}
	left := len(taken)
	for _, p := range record.Plan.Projects {
		out := folder.Proposed{Name: p.Name, Why: p.Why, Existing: p.Existing}
		for _, m := range p.Members {
			if want[m.Path] {
				out.Repositories = append(out.Repositories, m.Path)
				left--
			}
		}
		if len(out.Repositories) == 0 {
			continue
		}
		// One that the plan began to make. A project of the same name that
		// holds none of it is another's.
		if slices.ContainsFunc(p.Members, func(m folder.Member) bool {
			r := f.Repository(m.Path)
			return r != nil && r.Held != nil && r.Held.Name == p.Name
		}) {
			out.Existing = true
		}
		reply.Projects = append(reply.Projects, out)
	}
	if left > 0 || len(reply.Projects) == 0 {
		return nil
	}
	known := func(name string) bool {
		return slices.ContainsFunc(reply.Projects, func(p folder.Proposed) bool { return p.Name == name }) ||
			slices.ContainsFunc(f.Projects, func(p project.Project) bool { return p.Name == name })
	}
	for _, l := range record.Plan.Links {
		// A requirement of a project that is in neither would be refused.
		if l.Judged != "" && known(l.From) && known(l.To) {
			reply.Requires = append(reply.Requires, folder.Judged{From: l.From, To: l.To, Why: l.Judged})
		}
	}
	return &reply
}

// An onboardProposal is what onboard-check, -select and -apply are given.
type onboardProposal struct {
	Folder string `json:"folder"`
	// Left out when empty, so that what an earlier run approved is named as before.
	FolderID string          `json:"folder_id,omitempty"`
	Digest   string          `json:"digest"`
	Reply    json.RawMessage `json:"reply"`
	Words    string          `json:"words"`
	folder.Limits
}

// plan reads the folder again and makes the plan of the proposal.
func (x onboardProposal) plan(h project.Home) (f *folder.Facts, plan folder.Plan, refused string, stale bool, err error) {
	if err = sameFolder(x.Folder, x.FolderID); err != nil {
		return
	}
	if f, err = folderFacts(h, x.Folder); err != nil {
		return
	}
	if f.Digest() != x.Digest {
		return f, plan, "the repositories or the projects changed", true, nil
	}
	var reply folder.Proposal
	bad := json.Unmarshal(x.Reply, &reply)
	if bad != nil {
		bad = fmt.Errorf("it is not the object that is asked for: %w", bad)
	} else {
		plan, bad = f.Plan(proposalOf(f, reply))
	}
	if bad != nil {
		return f, plan, bad.Error(), false, nil
	}
	f.Estimate(&plan)
	return
}

type onboardChecked struct {
	OK       bool     `json:"ok"`
	Refused  string   `json:"refused,omitempty"`
	Stale    bool     `json:"stale,omitempty"` // read again
	Pages    []string `json:"pages"`
	Question string   `json:"question,omitempty"`
}

func onboardCheck(h project.Home, x onboardProposal) (onboardChecked, error) {
	f, plan, refused, stale, err := x.plan(h)
	if err != nil || refused != "" {
		return onboardChecked{Refused: refused, Stale: stale, Pages: []string{}}, err
	}
	record, err := loadOnboarding(h, x.Folder)
	if err != nil {
		return onboardChecked{Pages: []string{}}, err
	}
	question := marked(folder.Question(plan, x.Limits) + stillChosen(record.Extract))
	pages := f.Pages(plan, x.Limits, marked)
	return onboardChecked{OK: true, Pages: pages, Question: question}, nil
}

// stillChosen says which extractions an earlier answer chose and have not
// started.
func stillChosen(list []chosenExtraction) string {
	var names []string
	more := 0
	for _, e := range list {
		switch {
		case e.State != extractPending:
		case len(names) == 20:
			more++
		default:
			names = append(names, inQuotes(e.Name))
		}
	}
	if len(names) == 0 {
		return ""
	}
	text := "\n\nChosen before and not started, and still chosen whatever you answer: " + strings.Join(names, ", ")
	if more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text + ". They share the limit."
}

type onboardSelected struct {
	OK      bool   `json:"ok"`
	Refused string `json:"refused,omitempty"`
	Stale   bool   `json:"stale,omitempty"`
	folder.Choice
}

func onboardSelect(h project.Home, x onboardProposal) (onboardSelected, error) {
	_, plan, refused, stale, err := x.plan(h)
	if err != nil || refused != "" {
		return onboardSelected{Refused: refused, Stale: stale}, err
	}
	choice, bad := folder.Select(plan, x.Words, x.Limits)
	if bad != nil {
		return onboardSelected{Refused: bad.Error()}, nil
	}
	return onboardSelected{OK: true, Choice: choice}, nil
}

type onboardApplied struct {
	Applied bool `json:"applied"`
	// More says that the plan is not carried out whole yet: ask again. The
	// counts say how far it is.
	More    bool   `json:"more,omitempty"`
	Count   int    `json:"count,omitempty"`
	Of      int    `json:"of,omitempty"`
	Noted   int    `json:"noted,omitempty"`
	NotedOf int    `json:"noted_of,omitempty"`
	Why     string `json:"why,omitempty"` // when nothing was applied
	Summary string `json:"summary"`
}

// onboardApply records an approved proposal and carries it out. Asked again,
// it goes on from where it came.
func onboardApply(h project.Home, x onboardProposal) (onboardApplied, error) {
	var out onboardApplied
	unlock, err := onboardLock(h, x.Folder, "lock", true)
	if err != nil {
		return out, err
	}
	defer unlock()
	if err := sameFolder(x.Folder, x.FolderID); err != nil {
		return out, err
	}
	record, err := loadOnboarding(h, x.Folder)
	if err != nil {
		return out, err
	}
	if asked := digest(x); record.Asked != asked {
		_, plan, refused, stale, err := x.plan(h)
		if err != nil {
			return out, err
		}
		var choice folder.Choice
		if refused == "" {
			if choice, err = folder.Select(plan, x.Words, x.Limits); err != nil {
				refused = err.Error()
			}
		}
		if stale {
			refused += " since the plan was shown; nothing was changed"
		}
		if refused != "" {
			out.Why = refused
			return out, nil
		}
		// What was approved before and is not carried out yet, or was chosen
		// and has not started, stays so.
		if !record.Done {
			for _, old := range record.Plan.Links {
				if !slices.ContainsFunc(plan.Links, func(l folder.Link) bool { return l.From == old.From && l.To == old.To }) {
					plan.Links = append(plan.Links, old)
				}
			}
		}
		record = onboarding{Folder: x.Folder, FolderID: x.FolderID, Asked: asked, Plan: plan, Choice: choice,
			Extract: approvedExtractions(record.Extract, plan, choice), Applied: record.Applied, Spent: x.Spent}
		if err := record.save(h); err != nil {
			return out, err
		}
	}
	return carryOut(h, &record, onboardStepLasts, os.Stderr)
}

// carryOut makes what of the recorded plan is not there yet, starting no
// further part after limit, and records it.
func carryOut(h project.Home, record *onboarding, limit time.Duration, errw io.Writer) (onboardApplied, error) {
	out := onboardApplied{Applied: true}
	f, err := folderFacts(h, record.Folder)
	if err != nil {
		return out, err
	}
	// Set while this goes on, so that a kill leaves it to be finished.
	record.Done = false
	if err := record.save(h); err != nil {
		return out, err
	}
	a := makeAnswer{Made: []madeProject{}, Failed: []notMade{}, Requires: []requirement{}}
	if err := makePlan(h, f, record.Plan, &a, limit, errw); err != nil {
		return out, err
	}
	if a.More {
		out.More, out.Count, out.Of = true, len(a.Made), len(record.Plan.Projects)
		out.Noted, out.NotedOf = len(a.Requires), len(record.Plan.Links)
		return out, nil
	}
	lines, done, err := finishPlan(h, record, a)
	if err != nil {
		return out, err
	}
	lines = append(lines, inPlanar(h, a.Made)...)
	record.Done = done
	record.Applied++
	out.Summary = strings.Join(append(lines, record.Choice.Notes...), "\n")
	return out, record.save(h)
}

// inPlanar says when Planar does not know all that was made.
func inPlanar(h project.Home, made []madeProject) []string {
	if len(made) == 0 {
		return nil
	}
	ids := make([]string, len(made))
	for i, m := range made {
		ids[i] = m.ID
	}
	missing, there, err := h.NotInPlanar(ids)
	switch {
	case !there:
		return []string{"Planar is not installed or is off: the projects are in Forma's home only."}
	case err != nil:
		return []string{"Planar could not be asked whether it has the projects: " + line(err.Error(), 600)}
	case len(missing) > 0:
		return []string{"Not in Planar's registry: " + strings.Join(missing, ", ")}
	}
	return nil
}

// finishPlan words what was made and settles which extractions are chosen.
// done is false when a requirement was not kept.
func finishPlan(h project.Home, record *onboarding, a makeAnswer) (lines []string, done bool, err error) {
	done = true
	lines = []string{fmt.Sprintf("%d projects made.", len(a.Made))}
	ids := map[string]string{}
	for _, m := range a.Made {
		repos := make([]string, len(m.Repositories))
		for i, p := range m.Repositories {
			repos[i] = inQuotes(p)
		}
		ids[m.Name] = m.ID
		lines = append(lines, fmt.Sprintf("%s (%s): %s", inQuotes(m.Name), m.ID, strings.Join(repos, ", ")))
	}
	for _, n := range a.Failed {
		lines = append(lines, fmt.Sprintf("Not made, %s: %s", inQuotes(n.Project), line(n.Why, 600)))
	}
	for _, r := range a.Requires {
		words := fmt.Sprintf("%s requires %s", inQuotes(r.From), inQuotes(r.To))
		if r.Kept {
			lines = append(lines, "Kept in "+inQuotes(r.From)+" as a note: "+words+", "+r.Source())
		} else {
			done = false
			lines = append(lines, "Not kept, "+words+": "+line(r.Why, 600))
		}
	}
	projects, _, err := h.List()
	if err != nil {
		return nil, false, err
	}
	chosen := []chosenExtraction{}
	for _, name := range record.Choice.Names {
		id, ok := ids[name]
		if !ok {
			continue
		}
		e := chosenExtraction{Name: name, ID: id, USD: record.Choice.USD[name], State: extractPending}
		if !slices.Contains(record.Ran, id) {
			chosen = append(chosen, e)
		} else if !slices.ContainsFunc(record.Extract, func(x chosenExtraction) bool { return x.ID == id }) {
			lines = append(lines, fmt.Sprintf("the extraction of %s was started for this plan and is not started again; to run it: forma %s",
				inQuotes(name), strings.Join(e.args(), " ")))
		}
	}
	// What was chosen before and has not ended stays on the record, also a
	// project that could not be made yet.
	for _, old := range record.Extract {
		if slices.ContainsFunc(chosen, func(e chosenExtraction) bool { return e.Name == old.Name || e.ID == old.ID }) {
			continue
		}
		if old.ID == "" {
			i := slices.IndexFunc(projects, func(p project.Project) bool {
				return p.Name == old.Name && slices.ContainsFunc(old.Dirs, func(dir string) bool { return holds(p, dir) })
			})
			switch {
			case i >= 0:
				old.ID, old.Dirs = projects[i].ID, nil
			case !slices.ContainsFunc(old.Dirs, func(dir string) bool {
				return !slices.ContainsFunc(projects, func(p project.Project) bool { return holds(p, dir) })
			}):
				lines = append(lines, fmt.Sprintf("%s is no longer chosen for extraction: its repositories are in other projects", inQuotes(old.Name)))
				continue
			}
		}
		chosen = append(chosen, old)
	}
	chosen, cut := fitShares(chosen, record.Choice.Max-record.Spent)
	record.Extract = chosen
	return append(lines, cut...), done, nil
}

// approvedExtractions is what is chosen once a plan is approved: its choice,
// of projects that are not made yet, and what earlier choices left.
func approvedExtractions(old []chosenExtraction, plan folder.Plan, choice folder.Choice) []chosenExtraction {
	out := []chosenExtraction{}
	dirs := map[string][]string{}
	for _, p := range plan.Projects {
		for _, m := range p.Members {
			dirs[p.Name] = append(dirs[p.Name], m.Dir)
		}
		if slices.Contains(choice.Names, p.Name) {
			out = append(out, chosenExtraction{Name: p.Name, Dirs: dirs[p.Name], USD: choice.USD[p.Name], State: extractPending})
		}
	}
	for _, e := range old {
		if slices.ContainsFunc(out, func(x chosenExtraction) bool { return x.Name == e.Name }) {
			continue
		}
		if e.ID == "" {
			e.Dirs = append(slices.Clone(e.Dirs), dirs[e.Name]...)
			slices.Sort(e.Dirs)
			e.Dirs = slices.Compact(e.Dirs)
		}
		out = append(out, e)
	}
	return out
}

// fitShares lowers the pending shares so that together they are at most
// limit, each by the same part, and says what that changed. One left below the
// least is taken off.
func fitShares(list []chosenExtraction, limit float64) ([]chosenExtraction, []string) {
	cents := func(usd float64) float64 { return math.Floor(usd*100 + 1e-6) }
	total, most := 0.0, math.Max(0, cents(limit))
	for _, e := range list {
		if e.State == extractPending {
			total += cents(e.USD)
		}
	}
	if total <= most {
		return list, nil
	}
	out := []chosenExtraction{}
	said := []string{fmt.Sprintf("the shares of the extractions were lowered so that together they are at most %.2f USD", most/100)}
	for _, e := range list {
		if e.State == extractPending {
			e.USD = math.Floor(cents(e.USD)*most/total) / 100
			if e.USD < folder.LeastUSD {
				note := fmt.Sprintf("the limit leaves nothing to extract %s with: it is only registered", inQuotes(e.Name))
				if e.ID != "" {
					note += "; to extract it: forma extract " + e.ID
				}
				said = append(said, note)
				continue
			}
		}
		out = append(out, e)
	}
	return out, said
}
