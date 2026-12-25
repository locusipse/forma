package extract

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// The view is the facts as a model is given them, within a budget of bytes.
// What does not fit is left out in a fixed order, and each thing left out is
// said.

type viewRepository struct {
	Name      string         `json:"name"`
	Revision  string         `json:"revision"`
	Files     int            `json:"files"`
	Languages map[string]int `json:"languages"`
	Packages  []Package      `json:"packages,omitempty"`
	Entries   []string       `json:"entry_points,omitempty"`
	Tests     int            `json:"test_files"`
	Readme    string         `json:"readme,omitempty"`
	Dirs      []viewDir      `json:"folders"`
}

type viewDir struct {
	Path      string   `json:"path"`
	Files     int      `json:"files"`
	Names     []string `json:"names,omitempty"`
	Languages []string `json:"languages,omitempty"`
	Tests     int      `json:"test_files,omitempty"`
	Surface   string   `json:"public_surface,omitempty"`
}

type viewDependency struct {
	From string `json:"from"`
	To   string `json:"to"`
	By   string `json:"stated_by"`
}

// A View is what a model reads of the code.
type View struct {
	Repositories []viewRepository `json:"repositories"`
	Dependencies []viewDependency `json:"declared_dependencies"`
	LeftOut      []string         `json:"left_out"`
}

type limits struct {
	names, surface, depth, depends, dependencies, dirs int
	packages, entries                                  int
	readme                                             bool
}

// The steps of leaving out, each with what it says.
var steps = []struct {
	change func(*limits)
	says   string
}{
	{func(l *limits) {}, ""},
	{func(l *limits) { l.surface, l.names = 400, 8 }, "public surfaces are cut to 400 bytes a folder and file names to 8"},
	{func(l *limits) { l.surface = 0 }, "public surfaces"},
	{func(l *limits) { l.names = 0 }, "file names"},
	{func(l *limits) { l.readme = false }, "README texts"},
	{func(l *limits) { l.depth = 3 }, "folders more than 3 deep, counted in the folder above"},
	{func(l *limits) { l.depth = 2 }, "folders more than 2 deep"},
	{func(l *limits) { l.depends, l.dependencies = 20, 200 }, "dependencies past the first 20 of a build file and 200 between folders"},
	{func(l *limits) { l.depth = 1 }, "folders more than 1 deep"},
	{func(l *limits) { l.dirs, l.dependencies, l.depends = 100, 60, 5 }, "folders past the first 100 of a repository, and most dependencies"},
	{func(l *limits) { l.dirs, l.dependencies, l.depends = 30, 20, 0 }, "folders past the first 30 of a repository"},
	{func(l *limits) { l.packages, l.entries = 30, 10 }, "packages past the first 30 and entry points past the first 10 of a repository"},
	{func(l *limits) { l.packages, l.entries, l.dirs = 10, 5, 10 }, "packages and folders past the first 10 of a repository"},
	{func(l *limits) { l.packages, l.entries, l.dirs, l.dependencies = 3, 1, 3, 5 }, "most packages, entry points, folders and dependencies"},
	{func(l *limits) { l.packages, l.entries, l.dirs, l.dependencies = 0, 0, 1, 0 }, "packages, entry points, dependencies and the folders below the root"},
}

func inside(scope []Place, p Place) bool {
	return scope == nil || slices.ContainsFunc(scope, func(s Place) bool { return s.Holds(p) })
}

// View gives the facts of the places of scope, all of them when scope is nil,
// in at most budget bytes where that can be done: the caller checks the size.
// LeftOut says what did not fit.
func (f *Facts) View(scope []Place, budget int) View {
	l := limits{names: 30, surface: 2000, depth: 99, depends: 200, dependencies: 1000, dirs: 2000, packages: maxManifests, entries: 50, readme: true}
	var v View
	var left []string
	for _, step := range steps {
		step.change(&l)
		if step.says != "" {
			left = append(left, "left out to fit the model's turn: "+step.says)
		}
		var cut []string
		v, cut = f.view(scope, l)
		v.LeftOut = append(append(append([]string{}, f.LeftOut...), left...), cut...)
		if b, _ := json.Marshal(v); len(b) <= budget {
			break
		}
	}
	return v
}

func (f *Facts) view(scope []Place, l limits) (View, []string) {
	v := View{Repositories: []viewRepository{}, Dependencies: []viewDependency{}}
	// What a limit cut, of what would else have been given.
	cuts := map[string]bool{}
	note := func(cut bool, what string) {
		if cut {
			cuts[what] = true
		}
	}
	for _, r := range f.Repositories {
		if scope != nil && !slices.ContainsFunc(scope, func(s Place) bool { return s.Repository == r.Name }) {
			continue
		}
		one := viewRepository{Name: r.Name, Revision: r.Revision, Files: r.Files, Languages: r.Languages, Tests: r.Tests, Dirs: []viewDir{}}
		if l.readme {
			one.Readme = r.Readme
			note(strings.HasSuffix(r.Readme, " [cut]"), "README texts past their first 1500 bytes")
		}
		// The ones nearest the root are kept when some have to go.
		packages := slices.Clone(r.Packages)
		slices.SortStableFunc(packages, func(a, b Package) int { return depth(a.Dir) - depth(b.Dir) })
		for _, p := range packages {
			if !inside(scope, Place{r.Name, p.Dir}) {
				continue
			}
			note(len(p.Depends) > l.depends, "dependencies of a build file")
			p.Depends = first(p.Depends, l.depends)
			one.Packages = append(one.Packages, p)
		}
		note(len(one.Packages) > l.packages, "packages of a repository past a limit")
		one.Packages = first(one.Packages, l.packages)
		for _, e := range r.Entries {
			if inside(scope, Place{r.Name, e}) {
				one.Entries = append(one.Entries, e)
			}
		}
		note(len(one.Entries) > l.entries, "entry points of a repository past a limit")
		one.Entries = first(one.Entries, l.entries)
		deeper := map[string]int{}
		for _, d := range r.Dirs {
			if parts := strings.Split(d.Path, "/"); d.Path != "" && len(parts) > l.depth {
				deeper[strings.Join(parts[:l.depth], "/")] += d.Files
			}
		}
		for _, d := range r.Dirs {
			if d.Path != "" && len(strings.Split(d.Path, "/")) > l.depth || !inside(scope, Place{r.Name, d.Path}) {
				continue
			}
			note(l.names > 0 && len(d.Names) > l.names, "file names past the first of a folder")
			note(l.surface > 0 && len(d.Surface) > l.surface, "public surfaces past their first bytes")
			one.Dirs = append(one.Dirs, viewDir{Path: d.Path, Files: d.Files + deeper[d.Path], Names: first(d.Names, l.names),
				Languages: d.Languages, Tests: d.Tests, Surface: short(d.Surface, l.surface)})
		}
		if len(one.Dirs) > l.dirs {
			note(true, "folders of a repository past a limit")
			one.Dirs = one.Dirs[:l.dirs]
		}
		v.Repositories = append(v.Repositories, one)
	}
	for _, d := range f.Dependencies {
		if inside(scope, d.From) || inside(scope, d.To) {
			if len(v.Dependencies) >= l.dependencies {
				note(true, "dependencies between folders past a limit")
				break
			}
			v.Dependencies = append(v.Dependencies, viewDependency{d.From.String(), d.To.String(), d.By})
		}
	}
	said := []string{}
	for what := range cuts {
		said = append(said, "cut to fit the model's turn: "+what)
	}
	sort.Strings(said)
	return v, said
}

func depth(dir string) int {
	if dir == "" {
		return 0
	}
	return strings.Count(dir, "/") + 1
}

func first[T any](list []T, n int) []T {
	if len(list) > n {
		return list[:n]
	}
	return list
}

func short(s string, n int) string {
	if n == 0 {
		return ""
	}
	return cut(s, n)
}

// Size says how much of the code there is, in words.
func (f *Facts) Size() string {
	files, bytes := 0, int64(0)
	for _, r := range f.Repositories {
		files, bytes = files+r.Files, bytes+r.Bytes
	}
	return fmt.Sprintf("%d files, %d KB, in %d of the project's repositories", files, (bytes+1023)/1024, len(f.Repositories))
}
