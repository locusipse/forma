package cli

// forma project scan and forma project make: projects from a folder of
// repositories. scan says what the folder holds, and make checks a plan of
// projects against it and makes them. A repository is only read.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/locusipse/forma/internal/patch"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/folder"
	"github.com/locusipse/forma/internal/project"
)

type scanAnswer struct {
	Forma        string              `json:"forma"` // "project-scan"
	Version      int                 `json:"version"`
	Folder       string              `json:"folder"`
	Digest       string              `json:"digest"`
	Repositories []scanned           `json:"repositories"`
	Dependencies []folder.Dependency `json:"dependencies"`
	Skipped      []string            `json:"skipped"`
}

type scanned struct {
	Path      string     `json:"path"`
	Dir       string     `json:"dir"`
	Remote    string     `json:"remote,omitempty"`
	Revision  string     `json:"revision,omitempty"`
	Date      string     `json:"date,omitempty"`
	Files     int        `json:"files"`
	Bytes     int64      `json:"bytes"`
	Languages []string   `json:"languages"`
	Readme    string     `json:"readme,omitempty"`
	Project   *scannedIn `json:"project,omitempty"` // the one that has it
}

type scannedIn struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// A makeAnswer is what project make answers.
type makeAnswer struct {
	Forma   string `json:"forma"` // "project-make"
	Version int    `json:"version"`
	Folder  string `json:"folder"`
	// Plan is what would be made, with --try.
	Plan     *folder.Plan  `json:"plan,omitempty"`
	Made     []madeProject `json:"made"`
	Failed   []notMade     `json:"failed"`
	Requires []requirement `json:"requires"`
	Skipped  []string      `json:"skipped"`
	// More says that the time of --limit was up: run the plan again.
	More bool `json:"more,omitempty"`
}

type madeProject struct {
	Name         string   `json:"name"`
	ID           string   `json:"id"`
	Repositories []string `json:"repositories"`
}

type notMade struct {
	Project string `json:"project"`
	Why     string `json:"why"`
}

type requirement struct {
	folder.Link
	Kept bool   `json:"kept"` // as a note in the requiring project
	Why  string `json:"why,omitempty"`
}

// readFolder reads the facts of the repositories below a folder.
func readFolder(h project.Home, dir string, errw io.Writer) (*folder.Facts, int) {
	abs, err := filepath.Abs(dir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return nil, fail(errw, err)
	}
	projects, problems, err := h.List()
	if err != nil {
		return nil, fail(errw, err)
	}
	for _, p := range problems {
		fmt.Fprintln(errw, "forma:", p)
	}
	f, err := folder.Read(context.Background(), abs, projects)
	if err != nil {
		return nil, fail(errw, err)
	}
	return f, ExitOK
}

func runProjectScan(args []string, out, errw io.Writer) int {
	fs := newFlags("project scan", "<folder>", errw)
	asJSON := fs.Bool("json", false, "write the answer as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		fs.Usage()
		return ExitUsage
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	f, code := readFolder(h, pos[0], errw)
	if code != ExitOK {
		return code
	}
	a := scanAnswer{Forma: "project-scan", Version: 1, Folder: f.Folder, Digest: f.Digest(), Repositories: []scanned{},
		Dependencies: append([]folder.Dependency{}, f.Dependencies...), Skipped: append([]string{}, f.Skipped...)}
	for _, r := range f.Repositories {
		s := scanned{Path: r.Path, Dir: r.Dir, Remote: r.Remote, Revision: r.Revision, Date: r.Date, Files: r.Files,
			Bytes: r.Bytes, Languages: r.Languages, Readme: r.Readme}
		if r.Held != nil {
			s.Project = &scannedIn{r.Held.ID, r.Held.Name}
		}
		a.Repositories = append(a.Repositories, s)
	}
	if *asJSON {
		return writeAnswer(a, out, errw)
	}
	for _, r := range a.Repositories {
		in := ""
		if r.Project != nil {
			in = "  in project " + r.Project.Name
		}
		fmt.Fprintf(out, "%s  %d files  %s%s\n", r.Path, r.Files, strings.Join(r.Languages, ", "), in)
	}
	for _, d := range a.Dependencies {
		fmt.Fprintf(out, "%s requires %s (%s)\n", d.From, d.To, d.File)
	}
	for _, s := range a.Skipped {
		fmt.Fprintln(out, s)
	}
	return ExitOK
}

func runProjectMake(args []string, out, errw io.Writer) int {
	fs := newFlags("project make", "<folder> <file | ->", errw)
	try := fs.Bool("try", false, "check the plan and say what it would make, and make nothing")
	limit := fs.Duration("limit", 0, "start no further part after this long, such as 3m, and answer \"more\": run the plan again (default: no limit)")
	usage := fs.Usage
	fs.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nThe input is one JSON object:")
		fmt.Fprintln(errw, `  {"digest": "<of project scan>", "projects": [{"name": "...", "existing": false, "repositories": ["<path>"], "why": "..."}], "requires": [{"from": "<project>", "to": "<project>", "why": "..."}], "leave": ["<path>"]}`)
		fmt.Fprintln(errw, "It answers JSON. Exit codes: 0 made, 1 refused and nothing made, or a part could not be made, 2 usage or I/O error.")
	}
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if len(pos) != 2 {
		fs.Usage()
		return ExitUsage
	}
	var raw []byte
	var err error
	if pos[1] == "-" {
		raw, err = io.ReadAll(stdin)
	} else {
		raw, err = os.ReadFile(pos[1])
	}
	if err != nil {
		return fail(errw, fmt.Errorf("read the plan: %w", err))
	}
	refuse := func(kind, why string) int {
		if code := writeAnswer(changeRefused{"project-make", 1, kind, why}, out, errw); code != ExitOK {
			return code
		}
		fmt.Fprintln(errw, "forma:", why)
		return ExitProblems
	}
	var proposal folder.Proposal
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err = dec.Decode(&proposal)
	if err == nil {
		if _, more := dec.Token(); !errors.Is(more, io.EOF) {
			err = errors.New("there is more than one value")
		}
	}
	if err != nil {
		return refuse("plan", fmt.Sprintf("the plan cannot be read: %v", err))
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	f, code := readFolder(h, pos[0], errw)
	if code != ExitOK {
		return code
	}
	if proposal.Digest != "" && !f.Current(proposal) {
		return refuse("folder-changed", "the repositories or the projects changed since the folder was scanned: nothing is made")
	}
	plan, err := f.Plan(proposal)
	if err != nil {
		return refuse("plan", err.Error())
	}
	a := makeAnswer{Forma: "project-make", Version: 1, Folder: f.Folder, Made: []madeProject{}, Failed: []notMade{},
		Requires: []requirement{}, Skipped: append([]string{}, f.Skipped...)}
	if *try {
		a.Plan = &plan
		return writeAnswer(a, out, errw)
	}
	if err := makePlan(h, f, plan, &a, *limit, errw); err != nil {
		return fail(errw, err)
	}
	if code := writeAnswer(a, out, errw); code != ExitOK {
		return code
	}
	if a.More || len(a.Failed) > 0 || slices.ContainsFunc(a.Requires, func(r requirement) bool { return !r.Kept }) {
		return ExitProblems
	}
	return ExitOK
}

// makePlan makes the projects of a plan and keeps its requirements. Each part
// is looked for before it is made, so that a plan carried out again, or one cut
// short at any point, goes on with no duplicate. A project that cannot be made
// does not stop the others. With a limit, no further part is started once it is
// up and one has been made, so that each run gets further.
func makePlan(h project.Home, f *folder.Facts, plan folder.Plan, a *makeAnswer, limit time.Duration, errw io.Writer) error {
	start, worked := time.Now(), false
	up := func() bool { return limit > 0 && worked && time.Since(start) > limit }
	projects, _, err := h.List()
	if err != nil {
		return err
	}
	failed, later := map[string]string{}, map[string]bool{}
	for i, p := range plan.Projects {
		lacking := slices.ContainsFunc(p.Members, func(m folder.Member) bool {
			return !slices.ContainsFunc(projects, func(x project.Project) bool { return holds(x, m.Dir) })
		})
		if lacking && up() {
			a.More, later[p.Name] = true, true
			continue
		}
		err := makeProject(h, p, projects)
		switch {
		case err != nil:
			failed[p.Name] = err.Error()
		case lacking:
			worked = true
			fmt.Fprintf(errw, "forma: made project %s (%d of %d)\n", p.Name, i+1, len(plan.Projects))
		}
	}
	if projects, _, err = h.List(); err != nil {
		return err
	}
	made := map[string]project.Project{}
	for _, p := range plan.Projects {
		m := madeProject{Repositories: []string{}}
		var in project.Project
		for _, member := range p.Members {
			i := slices.IndexFunc(projects, func(x project.Project) bool { return x.Name == p.Name && holds(x, member.Dir) })
			if i >= 0 {
				in = projects[i]
				m.Repositories = append(m.Repositories, member.Path)
			} else if failed[p.Name] == "" && !later[p.Name] {
				failed[p.Name] = "the repository " + member.Path + " is not listed in it"
			}
		}
		if why := failed[p.Name]; why != "" {
			a.Failed = append(a.Failed, notMade{p.Name, why})
		}
		if in.ID != "" {
			made[p.Name] = in
			m.Name, m.ID = in.Name, in.ID
			a.Made = append(a.Made, m)
		}
	}
	find := func(name string) (project.Project, bool) {
		if p, ok := made[name]; ok {
			return p, true
		}
		// A requirement of or by a project that was there and gains nothing.
		if slices.ContainsFunc(plan.Projects, func(p folder.Planned) bool { return p.Name == name }) {
			return project.Project{}, false
		}
		i := slices.IndexFunc(projects, func(p project.Project) bool { return p.Name == name })
		if i < 0 {
			return project.Project{}, false
		}
		return projects[i], true
	}
	for _, l := range plan.Links {
		if later[l.From] || later[l.To] {
			continue
		}
		r := requirement{Link: l}
		from, okFrom := find(l.From)
		to, okTo := find(l.To)
		if !okFrom || !okTo {
			r.Why = "a project of the two was not made"
		} else {
			if up() && !noted(from, to) {
				a.More = true
				continue
			}
			made, err := keepRequirement(h, from, to, l)
			if err != nil {
				r.Why = err.Error()
			} else {
				r.Kept = true
				worked = worked || made
			}
		}
		a.Requires = append(a.Requires, r)
	}
	return nil
}

// holds reports whether the project has the repository at dir.
func holds(p project.Project, dir string) bool {
	mine, err := os.Stat(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(p.Repositories, func(r project.Repository) bool {
		st, err := os.Stat(r.Path)
		return r.Path != "" && err == nil && os.SameFile(st, mine)
	})
}

// makeProject makes the project, or adds to it what it lacks. have are the
// projects there were before.
func makeProject(h project.Home, p folder.Planned, have []project.Project) error {
	ref := p.ID
	var lacking []folder.Member
	for _, m := range p.Members {
		i := slices.IndexFunc(have, func(x project.Project) bool { return holds(x, m.Dir) })
		if i < 0 {
			lacking = append(lacking, m)
			continue
		}
		if x := have[i]; x.Name != p.Name || p.ID != "" && x.ID != p.ID {
			return fmt.Errorf("repository %s is in project %s", m.Path, x.Name)
		}
		ref = have[i].ID
	}
	for _, m := range lacking {
		var err error
		if ref == "" {
			var made project.Project
			made, err = h.Create(m.Dir, p.Name, m.As)
			ref = made.ID
		} else {
			_, err = h.Add(ref, m.Dir, m.As)
		}
		if err != nil {
			return fmt.Errorf("repository %s: %w", m.Path, err)
		}
	}
	return nil
}

// requirementName is the name of the drop that says a project is required. A
// name takes no dot; the digest keeps "a.b" and "a-b" apart.
func requirementName(other string) string {
	name := "requires-" + strings.ReplaceAll(other, ".", "-")
	if strings.Contains(other, ".") {
		name += "-" + shortSum(other)
	}
	return name
}

func shortSum(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:4])
}

// keepRequirement records in from's graph that it requires to, as a committed
// drop: no link can name a project before it exposes an item. made says that
// it wrote or committed something.
func keepRequirement(h project.Home, from, to project.Project, l folder.Link) (made bool, err error) {
	was := project.Head(from.Dir)
	defer func() { made = project.Head(from.Dir) != was }()
	graph := filepath.Join(from.Dir, project.GraphDir)
	if _, err := committing(true, from.Dir); err != nil {
		return false, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	g, _, err := arch.Load(graph)
	if err != nil {
		return false, err
	}
	name := requirementName(to.Name)
	message := "Record that this project requires " + to.Name
	n, err := g.Resolve(name)
	if err == nil {
		// Kept before, and perhaps not committed. One that was taken into the
		// graph is a drop no more.
		if n.Kind == arch.DropKind {
			_, err = keepNode(from.Dir, n, message)
		}
		return false, err
	}
	text := fmt.Sprintf("This project requires the project %s (%s).\n\nSource: %s.\n\nNo link records this yet: forma links a node to an item "+
		"the other project exposes, and it exposed none when this was written. Once it does, 'forma link add <node> %s <item>' records the link.\n",
		to.Name, to.ID, l.Source(), to.ID)
	id, _, err := g.AddDrop(name, "", []byte(text))
	if errors.Is(err, arch.ErrDrop) && strings.Contains(err.Error(), "is already used by") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = keepNamed(from.Dir, graph, id, message)
	return false, err
}

// noted reports that from already holds the committed drop that says it
// requires to.
func noted(from, to project.Project) bool {
	g, _, err := arch.Load(filepath.Join(from.Dir, project.GraphDir))
	if err != nil {
		return false
	}
	n, err := g.Resolve(requirementName(to.Name))
	if err != nil {
		return false
	}
	_, sum, err := project.AtHead(from.Dir, path.Join(project.GraphDir, n.ID, arch.NodeManifestFile))
	return err == nil && sum != patch.None
}
