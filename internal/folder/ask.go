package folder

// What onboarding tells a model and a person of the repositories of a folder,
// and what it reads of the person's answer.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The limits of the work, in USD. A turn's and the number of turns of the
// proposal are those the workflow keeps.
const (
	DefaultMaxUSD = 20.0
	MostMaxUSD    = 500.0
	LeastUSD      = 0.05
	mostExtract   = 50.0 // forma extract takes no more for one project
)

// What one run takes into projects. Those past it are taken by the next one.
const (
	maxRepositories = 300
	// maxPaths bounds the bytes of their paths together, so that they alone
	// cannot fill a model turn.
	maxPaths = 40_000
)

// Taken are the repositories in no project that one run takes, and how many
// more wait for another.
func (f *Facts) Taken() ([]*Repository, int) {
	out := f.New()
	take, size := 0, 0
	for take < min(len(out), maxRepositories) {
		if size += len(out[take].Path); size > maxPaths {
			break
		}
		take++
	}
	return out[:take], len(out) - take
}

// turnPrice is the estimated cost of a model turn that is given bytes of text:
// what a host sends whatever the task, what is read and what is written.
func turnPrice(bytes int) float64 {
	return float64(10_000+bytes/4)*3.0/1e6 + 4_000*15.0/1e6
}

// Estimate fills in what extracting each project of the plan is guessed to
// take.
func (f *Facts) Estimate(plan *Plan) {
	for i := range plan.Projects {
		plan.Projects[i].Turns, plan.Projects[i].Estimate = f.estimate(plan.Projects[i])
	}
}

// maxTask is how many bytes of facts a model turn is given: with the escaping
// of the turn's input, the earlier proposals and the instructions it stays
// within what a turn takes.
const maxTask = 120_000

// Task words the facts for a model. Every text of a repository is a value in
// JSON, so none of it can pose as anything else. What was cut to stay within
// maxTask is in the notes; code keeps all of it.
func (f *Facts) Task() (string, []string) {
	type repo struct {
		Path      string   `json:"repository"`
		Languages []string `json:"languages,omitempty"`
		Files     int      `json:"files"`
		Remote    string   `json:"remote,omitempty"`
		Readme    string   `json:"readme,omitempty"`
	}
	type held struct {
		Name         string   `json:"project"`
		Repositories []string `json:"repositories,omitempty"`
	}
	fresh, left := f.Taken()
	var existing []held
	in := map[string]int{}
	taken := map[string]bool{}
	for _, r := range f.Repositories {
		if r.Held == nil {
			continue
		}
		i, ok := in[r.Held.ID]
		if !ok {
			i = len(existing)
			in[r.Held.ID] = i
			existing = append(existing, held{Name: r.Held.Name})
		}
		existing[i].Repositories = append(existing[i].Repositories, r.Path)
		taken[r.Path] = true
	}
	for _, r := range fresh {
		taken[r.Path] = true
	}
	most, all := 0, 0 // dependencies of one repository, and of all
	needs := map[string]int{}
	for _, d := range f.Dependencies {
		if taken[d.From] && taken[d.To] {
			needs[d.From]++
			most, all = max(most, needs[d.From]), all+1
		}
	}

	// What is cut, one step after another until the task fits.
	cut := struct {
		readme, needs, projects int
		members, details        bool
	}{readme: maxReadme, needs: most, projects: len(existing), members: true, details: true}
	given := 0
	encode := func() string {
		list := []repo{}
		for _, r := range fresh {
			x := repo{Path: r.Path, Files: r.Files}
			if cut.details {
				x.Languages, x.Remote = r.Languages, remoteKey(r.Remote)
			}
			if cut.readme > 0 {
				x.Readme = line(r.Readme, cut.readme)
			}
			list = append(list, x)
		}
		var projects []held
		for _, p := range existing[:cut.projects] {
			if !cut.members {
				p.Repositories = nil
			}
			projects = append(projects, p)
		}
		deps := map[string][]string{}
		given = 0
		for _, d := range f.Dependencies {
			if taken[d.From] && taken[d.To] && len(deps[d.From]) < cut.needs {
				deps[d.From] = append(deps[d.From], d.To)
				given++
			}
		}
		data, err := json.Marshal(map[string]any{"existing_projects": projects, "repositories": list, "declared_dependencies": deps})
		if err != nil {
			panic(err) // only plain values are given
		}
		return string(data)
	}
	task := encode()
	over := func() bool { return len(task) > maxTask }
	for _, size := range []int{300, 120, 0} {
		if over() {
			cut.readme = size
			task = encode()
		}
	}
	for over() && cut.needs > 0 {
		cut.needs /= 2
		task = encode()
	}
	if over() {
		cut.members = false
		task = encode()
	}
	if over() {
		cut.details = false
		task = encode()
	}
	for over() && cut.projects > 0 {
		cut.projects /= 2
		task = encode()
	}

	var notes []string
	say := func(format string, args ...any) { notes = append(notes, fmt.Sprintf(format, args...)) }
	if cut.readme < maxReadme {
		say("the READMEs were cut to %d bytes each for the model, to fit its turn", cut.readme)
	}
	if given < all {
		say("%d of the %d declared dependencies are left out of what the model is given, to fit its turn; the plan keeps every one", all-given, all)
	}
	if !cut.members && len(existing) > 0 {
		say("the model is not told which repositories the existing projects hold, to fit its turn")
	}
	if !cut.details {
		say("the model is not told the languages and remotes of the repositories, to fit its turn")
	}
	if n := len(existing) - cut.projects; n > 0 {
		say("%d existing projects are not named to the model, to fit its turn: it adds nothing to them", n)
	}
	if left > 0 {
		say("%d repositories are past what one run takes (%d, fewer when their paths are long): run 'forma project onboard' again for them", left, maxRepositories)
	}
	return task, notes
}

// What an estimate is made of, beside the prices of package price. A turn of
// extract reads at most readBytes of facts.
const (
	readBytes    = 60_000
	filesASystem = 150
	mostSystems  = 8
	bytesPerFile = 60
	bytesAtLeast = 2_000
)

// estimate guesses the turns and the cost of extracting a project: one turn
// for the atlas and two for each system, of which there is guessed one for
// each repository or each filesASystem files, whichever is more.
func (f *Facts) estimate(p Planned) (int, float64) {
	files, repos := 0, len(p.Members)
	for _, m := range p.Members {
		if r := f.Repository(m.Path); r != nil {
			files += r.Files
		}
	}
	for _, r := range f.Repositories {
		if p.Existing && r.Held != nil && r.Held.ID == p.ID {
			files, repos = files+r.Files, repos+1
		}
	}
	systems := min(mostSystems, max(repos, int(math.Ceil(float64(files)/filesASystem)), 1))
	turns := 1 + 2*systems
	read := min(readBytes, bytesAtLeast+bytesPerFile*files)
	usd := float64(turns) * turnPrice(read)
	return turns, math.Ceil(usd*100) / 100
}

// howEstimated is said wherever an estimate is.
const howEstimated = "An estimate, not a price: one model turn for a project's atlas and two for each of its systems " +
	"(guessed as one per repository or per 150 files, at most 8), each reading up to 60 KB of facts, at 3 USD a million " +
	"tokens read and 15 a million written. Corrections add turns; a turn costs at most 1 USD."

// maxPage is how many bytes one question holds.
const maxPage = 14_000

// Limits is what a run may spend: max in all, of which spent is gone.
type Limits struct {
	Max   float64 `json:"max_cost_usd"`
	Spent float64 `json:"spent_usd"`
}

// Pages words a plan for the person, in as many questions as it takes: none
// of it is cut. show is how a text reads where it is asked; a question is
// measured as shown.
func (f *Facts) Pages(plan Plan, limits Limits, show func(string) string) []string {
	members := 0
	for _, p := range plan.Projects {
		members += len(p.Members)
	}
	lines := []string{fmt.Sprintf("%d repositories of %s go into %d projects.", members, quoted(f.Folder), len(plan.Projects)), ""}
	total := 0.0
	for i, p := range plan.Projects {
		kind := "new"
		if p.Existing {
			kind = "exists, gains"
		}
		lines = append(lines, fmt.Sprintf("%d. %s (%s), extraction estimate %.2f USD in %d turns", i+1, quoted(p.Name), kind, p.Estimate, p.Turns))
		if p.Why != "" {
			lines = append(lines, "   why: "+p.Why)
		}
		for _, m := range p.Members {
			lines = append(lines, "   - "+quoted(m.Path))
		}
		total += p.Estimate
	}
	lines = append(lines, "")
	if len(plan.Links) == 0 {
		lines = append(lines, "No project requires another.")
	}
	for _, l := range plan.Links {
		lines = append(lines, fmt.Sprintf("%s requires %s, %s", quoted(l.From), quoted(l.To), l.Source()))
	}
	_, notes := f.Task()
	lines = append(append(lines, f.Skipped...), notes...)
	lines = append(lines, "", "Approving writes this, and nothing in any repository:",
		"  - each new project is a folder of its own in Forma's home, made and registered with forma",
		"  - each requirement is kept as a note (a drop), committed in the requiring project; no link exists until the other project exposes an item")
	lines = append(lines, "",
		fmt.Sprintf("Extracting all of them: estimate %.2f USD. %s", total, howEstimated),
		fmt.Sprintf("Limit: at most %.2f USD in all, of which %.2f is spent on this proposal; extraction cannot pass the rest. --max-cost sets it.", limits.Max, limits.Spent))
	lines = append(lines, "", "Approving goes on to the choice of which to extract now; nothing is written before that choice.",
		"Rejecting changes nothing; a reason asks for another proposal.")
	var pages []string
	page := ""
	for _, line := range lines {
		for _, part := range parts(line, show) {
			if page != "" && len(page)+len(part)+1 > maxPage {
				pages = append(pages, page)
				page = ""
			}
			page += part + "\n"
		}
	}
	return append(pages, page)
}

// parts is a line as shown, in pieces that a question each holds.
func parts(line string, show func(string) string) []string {
	if shown := show(line); len(shown) <= maxPage {
		return []string{shown}
	}
	var out []string
	part := ""
	for _, r := range line {
		next := show(string(r))
		if len(part)+len(next) > maxPage {
			out = append(out, part)
			part = ""
		}
		part += next
	}
	return append(out, part)
}

// Question asks which projects to extract.
func Question(plan Plan, limits Limits) string {
	total := 0.0
	for _, p := range plan.Projects {
		total += p.Estimate
	}
	text := fmt.Sprintf("Which projects should be extracted now? Answer all, none, or their numbers or names with commas between. "+
		"The rest are only registered. Add 'limit N' to lower the limit of %.2f USD. Estimate for all of them: %.2f USD.",
		limits.Max, total)
	for i, p := range plan.Projects {
		line := fmt.Sprintf("\n%d. %s, estimate %.2f USD", i+1, quoted(p.Name), p.Estimate)
		if len(text)+len(line) > maxPage {
			return text + fmt.Sprintf("\nand %d more, numbered as in the plan", len(plan.Projects)-i)
		}
		text += line
	}
	return text
}

// Choice is the projects to extract and what each may cost.
type Choice struct {
	Names []string           `json:"extract"`
	USD   map[string]float64 `json:"shares"`
	Max   float64            `json:"max_cost_usd"`
	Notes []string           `json:"notes"`
}

var limitWords = regexp.MustCompile(`(?i)[,;]?\s*\blimit\s+\$?([0-9]+(?:\.[0-9]+)?)\s*(?:usd)?\s*$`)

// Select reads the person's words about which projects to extract.
func Select(plan Plan, words string, limits Limits) (Choice, error) {
	max := limits.Max
	words = strings.TrimSpace(words)
	if m := limitWords.FindStringSubmatch(words); m != nil {
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return Choice{}, errors.New("the limit is not a number")
		}
		max = math.Min(max, n)
		words = strings.TrimSpace(words[:len(words)-len(m[0])])
	}
	var names, unknown []string
	switch strings.ToLower(words) {
	case "all":
		for _, p := range plan.Projects {
			names = append(names, p.Name)
		}
	case "none":
	case "":
		return Choice{}, errors.New("answer all, none, or numbers or names")
	default:
		for _, w := range strings.Split(words, ",") {
			w = strings.TrimSpace(w)
			i := slices.IndexFunc(plan.Projects, func(p Planned) bool { return p.Name == w })
			if n, err := strconv.Atoi(w); i < 0 && err == nil && n >= 1 && n <= len(plan.Projects) {
				i = n - 1
			}
			switch {
			case w == "":
			case i < 0:
				unknown = append(unknown, quoted(w))
			case !slices.Contains(names, plan.Projects[i].Name):
				names = append(names, plan.Projects[i].Name)
			}
		}
	}
	if len(unknown) > 0 {
		return Choice{}, fmt.Errorf("no project is %s", strings.Join(unknown, ", "))
	}
	return share(plan, names, Limits{max, limits.Spent}), nil
}

// share gives each chosen project its part of what is left, by its estimate.
// forma extract is started with that part as its limit, so that together they
// cannot pass the whole.
func share(plan Plan, names []string, limits Limits) Choice {
	c := Choice{Names: []string{}, USD: map[string]float64{}, Max: limits.Max, Notes: []string{}}
	left := math.Max(0, limits.Max-limits.Spent)
	estimate := map[string]float64{}
	total := 0.0
	for _, p := range plan.Projects {
		if slices.Contains(names, p.Name) {
			estimate[p.Name] = p.Estimate
			total += p.Estimate
		}
	}
	var short, none []string
	sort.Strings(names)
	for _, p := range plan.Projects {
		if !slices.Contains(names, p.Name) {
			continue
		}
		usd := math.Floor(math.Min(mostExtract, left*estimate[p.Name]/total)*100) / 100
		if usd < LeastUSD {
			none = append(none, quoted(p.Name))
			continue
		}
		if usd < estimate[p.Name] {
			short = append(short, quoted(p.Name))
		}
		c.Names = append(c.Names, p.Name)
		c.USD[p.Name] = usd
	}
	if len(short) > 0 {
		c.Notes = append(c.Notes, "the limit is below the estimate for "+strings.Join(short, ", ")+": the extraction may stop before its end")
	}
	if len(none) > 0 {
		c.Notes = append(c.Notes, "the limit leaves nothing to extract "+strings.Join(none, ", ")+" with: it is only registered")
	}
	return c
}
