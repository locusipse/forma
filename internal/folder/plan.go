package folder

// A proposal of projects is checked here by code.

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/project"
)

// A Proposal is the plan a caller asks for: which repositories of a folder
// form which project, and which project requires which. A plan as Check gives
// it is made from one.
type Proposal struct {
	Digest   string     `json:"digest,omitempty"` // of the scan it was drawn up from
	Projects []Proposed `json:"projects"`
	Requires []Judged   `json:"requires"`
	// Leave are the repositories that are deliberately put in no project.
	Leave []string `json:"leave,omitempty"`
}

// Proposed is one project of a proposal.
type Proposed struct {
	Name string `json:"name"`
	// Existing says that Name is a project there already is, which gains the
	// repositories.
	Existing     bool     `json:"existing"`
	Repositories []string `json:"repositories"`
	Why          string   `json:"why"`
}

// Judged is a requirement that no file states.
type Judged struct {
	From string `json:"from"`
	To   string `json:"to"`
	Why  string `json:"why"`
}

// Member is one repository a project gains.
type Member struct {
	Path string `json:"path"`
	Dir  string `json:"dir"`
	As   string `json:"as"` // its name in the project
}

// Planned is one project of a plan.
type Planned struct {
	Name     string   `json:"name"`
	ID       string   `json:"id,omitempty"` // of an existing one
	Existing bool     `json:"existing,omitempty"`
	Members  []Member `json:"members"`
	Why      string   `json:"why,omitempty"`
	// What extracting it is guessed to take, where it was estimated.
	Turns    int     `json:"turns,omitempty"`
	Estimate float64 `json:"estimate_usd,omitempty"`
}

// Link is a requirement between two projects and where it comes from.
type Link struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Read   []string `json:"read,omitempty"`   // the files that state it
	Judged string   `json:"judged,omitempty"` // or why a model says so
}

// Source says where a requirement comes from.
func (l Link) Source() string {
	if len(l.Read) > 0 {
		shown := l.Read
		more := ""
		if len(shown) > 3 {
			shown, more = shown[:3], fmt.Sprintf(" and %d more", len(l.Read)-3)
		}
		names := make([]string, len(shown))
		for i, file := range shown {
			names[i] = quoted(file)
		}
		return "read from " + strings.Join(names, ", ") + more
	}
	return "judged: " + line(l.Judged, 200)
}

// Plan is what making a proposal does.
type Plan struct {
	Projects []Planned `json:"projects"`
	Links    []Link    `json:"requires"`
}

// nameForm is what forma takes as the name of a project or a repository.
var nameForm = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,59}$`)

var unnameable = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// repositoryName is a name forma takes for the repository at p.
func repositoryName(p string, taken map[string]bool) string {
	clean := func(s string) string {
		s = strings.TrimLeft(unnameable.ReplaceAllString(s, "-"), ".-")
		if s == "" {
			s = "repository"
		}
		return s[:min(len(s), 50)]
	}
	parts := strings.Split(p, "/")
	name := clean(parts[len(parts)-1])
	if taken[strings.ToLower(name)] {
		name = clean(strings.Join(parts, "-"))
	}
	base := name
	for i := 2; taken[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	taken[strings.ToLower(name)] = true
	return name
}

// Made are the repositories that the proposal itself put where it says: each
// is held by the project that it places it in. A proposal that was carried out
// in part, or whole, is then checked and carried out again.
func (f *Facts) Made(r Proposal) map[string]bool {
	made := map[string]bool{}
	for _, p := range r.Projects {
		for _, path := range p.Repositories {
			if repo := f.Repository(path); repo != nil && repo.Held != nil && repo.Held.Name == p.Name {
				made[path] = true
			}
		}
	}
	return made
}

// Current reports whether the digest is of the folder and the projects as they
// are, but for what the proposal itself has made.
func (f *Facts) Current(r Proposal) bool {
	return r.Digest == f.Digest() || r.Digest == f.digestWithout(f.Made(r))
}

// maxProblems is how many mistakes of a proposal are named at once.
const maxProblems = 10

// Plan checks a proposal against the facts and makes the plan of it: each
// repository that is in no project is in exactly one project of the proposal,
// or is left; no name is unknown; and every dependency a file states between
// two projects is kept as it is stated. An error says what is wrong, for
// another proposal.
func (f *Facts) Plan(r Proposal) (Plan, error) {
	var problems []string
	wrong := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	made := f.Made(r)
	want := map[string]bool{}
	for _, repo := range f.Repositories {
		if repo.Held == nil || made[repo.Path] {
			want[repo.Path] = true
		}
	}
	left := map[string]bool{}
	for _, path := range r.Leave {
		if !want[path] {
			wrong("%s is left, and it is not one of the repositories to place", quoted(path))
		}
		left[path] = true
	}
	existing := map[string][]project.Project{}
	for _, p := range f.Projects {
		existing[strings.ToLower(p.Name)] = append(existing[strings.ToLower(p.Name)], p)
	}
	in := map[string]string{} // repository path to project name
	for _, repo := range f.Repositories {
		if repo.Held != nil {
			in[repo.Path] = repo.Held.Name
		}
	}
	var plan Plan
	named := map[string]bool{}
	placed := map[string]bool{}
	for _, p := range r.Projects {
		key := strings.ToLower(p.Name)
		out := Planned{Name: p.Name, Why: line(p.Why, 300), Existing: p.Existing}
		taken := map[string]bool{}
		// A new project that this proposal began to make is there now.
		began := slices.ContainsFunc(p.Repositories, func(path string) bool { return made[path] })
		switch have := existing[key]; {
		case named[key]:
			wrong("two projects are named %s", quoted(p.Name))
		case p.Existing && (len(have) != 1 || have[0].Name != p.Name):
			wrong("%s is not the name of one existing project", quoted(p.Name))
		case p.Existing || began && len(have) == 1 && have[0].Name == p.Name:
			out.ID = have[0].ID
			for _, repo := range have[0].Repositories {
				taken[strings.ToLower(repo.Name)] = true
			}
		case !nameForm.MatchString(p.Name):
			wrong("%s is not a project name: letters, digits, dots, hyphens and underscores, at most 60, not starting with a dot or a hyphen", quoted(p.Name))
		case len(have) > 0:
			wrong("a project named %s already exists: add to it, or take another name", quoted(p.Name))
		}
		named[key] = true
		if len(p.Repositories) == 0 {
			wrong("project %s has no repository", quoted(p.Name))
		}
		for _, path := range p.Repositories {
			switch {
			case !want[path]:
				wrong("%s is not one of the repositories to place", quoted(path))
			case left[path]:
				wrong("%s is left and placed", quoted(path))
			case placed[path]:
				wrong("%s is in two projects: a repository is in one", quoted(path))
			default:
				placed[path], in[path] = true, p.Name
				out.Members = append(out.Members, Member{Path: path, Dir: f.Repository(path).Dir, As: repositoryName(path, taken)})
			}
		}
		plan.Projects = append(plan.Projects, out)
	}
	for _, repo := range f.Repositories {
		if want[repo.Path] && !placed[repo.Path] && !left[repo.Path] {
			wrong(`%s is in no project: place it, or name it in "leave"`, quoted(repo.Path))
		}
	}
	known := func(name string) bool {
		for _, p := range plan.Projects {
			if p.Name == name {
				return true
			}
		}
		have := existing[strings.ToLower(name)]
		return len(have) == 1 && have[0].Name == name
	}

	// What files state comes first, and only where one side is new: what two
	// projects there already are need is theirs.
	at := map[[2]string]int{}
	for _, d := range f.Dependencies {
		from, to := in[d.From], in[d.To]
		if from == "" || to == "" || from == to || !placed[d.From] && !placed[d.To] {
			continue
		}
		k := [2]string{from, to}
		i, ok := at[k]
		if !ok {
			i = len(plan.Links)
			at[k] = i
			plan.Links = append(plan.Links, Link{From: from, To: to})
		}
		plan.Links[i].Read = append(plan.Links[i].Read, d.From+"/"+d.File)
	}
	for _, j := range r.Requires {
		k := [2]string{j.From, j.To}
		_, stated := at[k]
		_, turned := at[[2]string{j.To, j.From}]
		switch {
		case !known(j.From) || !known(j.To):
			wrong("the requirement of %s by %s names a project that there is none of", quoted(j.To), quoted(j.From))
		case j.From == j.To:
			wrong("%s cannot require itself", quoted(j.From))
		case stated: // the files say it already
		case turned:
			wrong("files state that %s requires %s, not the reverse", quoted(j.To), quoted(j.From))
		case strings.TrimSpace(j.Why) == "":
			wrong("the requirement of %s by %s gives no reason", quoted(j.To), quoted(j.From))
		default:
			at[k] = len(plan.Links)
			plan.Links = append(plan.Links, Link{From: j.From, To: j.To, Judged: line(j.Why, 300)})
		}
	}
	if len(problems) > 0 {
		if n := len(problems) - maxProblems; n > 0 {
			problems = append(problems[:maxProblems], fmt.Sprintf("and %d more", n))
		}
		return Plan{}, errors.New(strings.Join(problems, "; "))
	}
	return plan, nil
}
