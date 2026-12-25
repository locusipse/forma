// Package extract draws a graph from existing code: what the repositories of a
// project state is read as fact, a model proposes systems, parts and features
// from those facts, and every name of a repository and every path it gives is
// checked against them.
//
// Code is read from the commit at HEAD through git, so that a revision says
// exactly what was read and nothing in a working tree is followed or run.
package extract

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/project"
)

// The bounds of what is read of one repository.
const (
	maxFiles       = 20000
	maxSourceBytes = 512 << 10 // of one file
	maxScanBytes   = 32 << 20  // of all the source that is scanned
	maxManifests   = 100
	maxReadme      = 1500
	maxSkipped     = 5   // skipped folders that are named, of one repository
	maxShown       = 100 // of the name of one, in bytes
)

// Facts is what the repositories of a project state.
type Facts struct {
	Repositories []*Repository
	Dependencies []Dependency
	LeftOut      []string // what was not read, and why
}

// A Repository is what one repository states at its HEAD.
type Repository struct {
	Name        string
	Revision    string
	Uncommitted int // files with changes that are not read
	Files       int
	Bytes       int64
	Languages   map[string]int
	Packages    []Package
	Entries     []string // the files or folders that hold an entry point
	Tests       int
	Readme      string
	Dirs        []*Dir // by path; the root is ""

	files map[string]bool
	dirs  map[string]*Dir
}

// A Dir is one folder, with what is directly in it.
type Dir struct {
	Path      string
	Files     int
	Names     []string
	Languages []string
	Tests     int
	Surface   string
}

// A Package is what one build file states.
type Package struct {
	Dir      string   `json:"dir"`
	Manifest string   `json:"manifest"`
	Name     string   `json:"name,omitempty"`
	Depends  []string `json:"depends,omitempty"`
}

// A Place is a folder or a file of a repository; the path "" is all of it.
type Place struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
}

// String writes a place as repository:path.
func (p Place) String() string {
	if p.Path == "" {
		return p.Repository + ":."
	}
	return p.Repository + ":" + p.Path
}

// Holds reports whether the place q is the place p or is inside it.
func (p Place) Holds(q Place) bool {
	return p.Repository == q.Repository && (p.Path == "" || q.Path == p.Path || strings.HasPrefix(q.Path, p.Path+"/"))
}

// A Dependency is one folder that a build file or an import says needs
// another.
type Dependency struct {
	From, To Place
	By       string // the file that says so
}

// Repository returns the facts of the repository with the name, or nil.
func (f *Facts) Repository(name string) *Repository {
	for _, r := range f.Repositories {
		if r.Name == name {
			return r
		}
	}
	return nil
}

// Has reports whether a place is in the facts.
func (f *Facts) Has(p Place) bool {
	r := f.Repository(p.Repository)
	return r != nil && (p.Path == "" || r.files[p.Path] || r.dirs[p.Path] != nil)
}

// Revisions is the commit each repository was read at.
func (f *Facts) Revisions() map[string]string {
	out := map[string]string{}
	for _, r := range f.Repositories {
		out[r.Name] = r.Revision
	}
	return out
}

// Read reads the facts of the repositories that are on this machine.
func Read(repositories []project.Repository) (*Facts, error) {
	f := &Facts{}
	var scans []scan
	for _, r := range repositories {
		if r.Path == "" {
			f.LeftOut = append(f.LeftOut, fmt.Sprintf("repository %s: it is not on this machine", r.Name))
			continue
		}
		repo, s, left, err := readRepository(r.Name, r.Path)
		if err != nil {
			return nil, fmt.Errorf("read the repository %s: %w", r.Name, err)
		}
		f.LeftOut = append(f.LeftOut, left...)
		if repo != nil {
			f.Repositories = append(f.Repositories, repo)
			scans = append(scans, s)
		}
	}
	f.depend(scans)
	return f, nil
}

func output(dir string, args ...string) (string, error) {
	cmd := project.GitCommand(dir, append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false"}, args...)...)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errs.String()))
	}
	return string(out), nil
}

type blob struct {
	path, id string
	size     int64
}

// blobs reads the content of files of HEAD with one git.
func blobs(dir string, list []blob, each func(b blob, content []byte) error) error {
	if len(list) == 0 {
		return nil
	}
	var in strings.Builder
	for _, b := range list {
		in.WriteString(b.id + "\n")
	}
	cmd := project.GitCommand(dir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(in.String())
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, pipe)
		_ = cmd.Wait()
	}()
	r := bufio.NewReader(pipe)
	for _, b := range list {
		head, err := r.ReadString('\n')
		if err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		fields := strings.Fields(head)
		if len(fields) != 3 {
			return fmt.Errorf("git cat-file: %s cannot be read", b.path)
		}
		n, err := strconv.Atoi(fields[2])
		if err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		content := make([]byte, n+1) // and the line end after it
		if _, err := io.ReadFull(r, content); err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		if err := each(b, content[:n]); err != nil {
			return err
		}
	}
	return nil
}

var vendored = []string{"vendor", "node_modules", "third_party", "build", "dist", "target"}

var languages = map[string]string{
	".go": "go", ".c": "c", ".h": "c", ".cc": "cpp", ".cpp": "cpp", ".cxx": "cpp", ".hpp": "cpp", ".hh": "cpp", ".cppm": "cpp",
	".ixx": "cpp", ".mpp": "cpp", ".ts": "ts", ".tsx": "ts", ".js": "js", ".jsx": "js", ".mjs": "js", ".cjs": "js", ".py": "python",
	".rs": "rust", ".swift": "swift", ".java": "java", ".kt": "kotlin", ".rb": "ruby", ".zig": "zig", ".lua": "lua", ".sh": "shell",
	".sql": "sql", ".cs": "csharp", ".php": "php", ".scala": "scala", ".ex": "elixir", ".m": "objc",
}

var manifests = []string{"go.mod", "package.json", "Cargo.toml", "pyproject.toml", "build.zig.zon", "CMakeLists.txt"}

func isTest(p string) bool {
	base := path.Base(p)
	stem := strings.TrimSuffix(base, path.Ext(base))
	if languages[path.Ext(base)] == "" {
		return false
	}
	if strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") ||
		strings.HasSuffix(stem, ".t") || strings.HasSuffix(stem, "Tests") || strings.HasPrefix(stem, "test_") {
		return true
	}
	return slices.ContainsFunc(strings.Split(path.Dir(p), "/"), func(s string) bool { return s == "test" || s == "tests" })
}

// Unseen reports whether a rune ends a line, controls or is not shown: a text
// with one can look like something else to a person.
func Unseen(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }

// usable reports whether a path can be named in a fact and in a node's from.
func usable(p string) bool {
	return utf8.ValidString(p) && !strings.ContainsAny(p, ",;@") && !strings.ContainsFunc(p, Unseen)
}

// shown writes a name from the code for a person: quoted, on one line, with
// nothing unseen in it, and short.
func shown(name string) string {
	return cut(strconv.QuoteToGraphic(strings.ToValidUTF8(name, "?")), maxShown)
}

// A scan is what the source readers found in a repository.
type scan struct {
	repo    *Repository
	imports []code.Import
}

func readRepository(name, dir string) (*Repository, scan, []string, error) {
	var left []string
	rev, err := output(dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return nil, scan{}, []string{fmt.Sprintf("repository %s: it has no commit", name)}, nil
	}
	r := &Repository{Name: name, Revision: strings.TrimSpace(rev), Languages: map[string]int{}, files: map[string]bool{}, dirs: map[string]*Dir{}}
	status, err := output(dir, "status", "--porcelain", "-z")
	if err != nil {
		return nil, scan{}, nil, err
	}
	r.Uncommitted = strings.Count(status, "\x00")
	tree, err := output(dir, "ls-tree", "-r", "-z", "--long", r.Revision)
	if err != nil {
		return nil, scan{}, nil, err
	}
	skipped, folders := map[string]int{}, map[string]int{}
	var source, build, readmes []blob
	scanned := int64(0)
	r.dir("")
	for _, entry := range strings.Split(tree, "\x00") {
		meta, file, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 {
			continue
		}
		size, _ := strconv.ParseInt(fields[3], 10, 64)
		parts := strings.Split(file, "/")
		under := slices.IndexFunc(parts[:len(parts)-1], func(s string) bool { return slices.Contains(vendored, s) || strings.HasPrefix(s, ".") })
		switch {
		case fields[1] != "blob" || fields[0] == "120000":
			skipped["links and submodules"]++
			continue
		case under >= 0:
			folders[strings.Join(parts[:under+1], "/")]++
			continue
		case !usable(file):
			skipped["files whose names hold a comma, a semicolon, an at sign, or a control or unseen character"]++
			continue
		case r.Files == maxFiles:
			skipped[fmt.Sprintf("files past the first %d", maxFiles)]++
			continue
		}
		r.files[file] = true
		r.Files++
		r.Bytes += size
		parent := path.Dir(file)
		if parent == "." {
			parent = ""
		}
		d := r.dir(parent)
		d.Files++
		d.Names = append(d.Names, path.Base(file))
		b := blob{file, fields[2], size}
		if lang := languages[path.Ext(file)]; lang != "" {
			r.Languages[lang]++
			if !slices.Contains(d.Languages, lang) {
				d.Languages = append(d.Languages, lang)
			}
			if isTest(file) {
				r.Tests++
				d.Tests++
			}
			switch lang {
			case "go", "c", "cpp", "ts", "js":
				if size > maxSourceBytes || scanned+size > maxScanBytes {
					skipped["source files too large to scan for imports and surfaces"]++
				} else {
					scanned += size
					source = append(source, b)
				}
			}
		}
		if slices.Contains(manifests, path.Base(file)) {
			if len(build) < maxManifests && size <= maxSourceBytes {
				build = append(build, b)
			} else {
				skipped["build files"]++
			}
		}
		if strings.EqualFold(path.Base(file), "README.md") && parent == "" && size <= maxSourceBytes {
			readmes = append(readmes, b)
		}
		switch base := path.Base(file); {
		case base == "main.rs" || base == "main.zig" || base == "__main__.py":
			r.Entries = append(r.Entries, file)
		}
	}
	others, inOthers := 0, 0
	for i, folder := range sorted(folders) {
		if i < maxSkipped {
			left = append(left, fmt.Sprintf("repository %s: %d files in %s", name, folders[folder], shown(folder)))
		} else {
			others, inOthers = others+1, inOthers+folders[folder]
		}
	}
	if others > 0 {
		left = append(left, fmt.Sprintf("repository %s: %d files in %d more folders that are not read", name, inOthers, others))
	}
	for _, what := range sorted(skipped) {
		left = append(left, fmt.Sprintf("repository %s: %d %s", name, skipped[what], what))
	}
	err = blobs(dir, build, func(b blob, content []byte) error {
		p, entries := readManifest(b.path, content)
		r.Packages = append(r.Packages, p)
		for _, e := range entries {
			if r.files[e] {
				r.Entries = append(r.Entries, e)
			}
		}
		return nil
	})
	if err != nil {
		return nil, scan{}, nil, err
	}
	err = blobs(dir, readmes, func(_ blob, content []byte) error {
		r.Readme = cut(strings.ToValidUTF8(string(content), "?"), maxReadme)
		return nil
	})
	if err != nil {
		return nil, scan{}, nil, err
	}
	imports, err := r.scanSource(dir, source, build)
	if err != nil {
		return nil, scan{}, nil, err
	}
	for _, d := range r.dirs {
		sort.Strings(d.Names)
		sort.Strings(d.Languages)
		r.Dirs = append(r.Dirs, d)
	}
	sort.Slice(r.Dirs, func(i, j int) bool { return r.Dirs[i].Path < r.Dirs[j].Path })
	sort.Strings(r.Entries)
	r.Entries = slices.Compact(r.Entries)
	return r, scan{r, imports}, left, nil
}

func sorted(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *Repository) dir(p string) *Dir {
	if d := r.dirs[p]; d != nil {
		return d
	}
	d := &Dir{Path: p}
	r.dirs[p] = d
	if p != "" {
		parent := path.Dir(p)
		if parent == "." {
			parent = ""
		}
		r.dir(parent)
	}
	return d
}

// scanSource gives the source of HEAD to the readers of package code, in a
// folder of its own that is removed afterwards.
func (r *Repository) scanSource(dir string, source, build []blob) ([]code.Import, error) {
	tmp, err := os.MkdirTemp("", "forma-read-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	list := slices.Clone(source)
	for _, b := range build {
		if b.path == "go.mod" {
			list = append(list, b)
		}
	}
	err = blobs(dir, list, func(b blob, content []byte) error {
		file := filepath.Join(tmp, filepath.FromSlash(b.path))
		if !filepath.IsLocal(filepath.FromSlash(b.path)) {
			return fmt.Errorf("%q leaves the repository", b.path)
		}
		if path.Ext(b.path) == ".go" && !strings.HasSuffix(b.path, "_test.go") && goMain(content) {
			r.Entries = append(r.Entries, b.path)
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		return os.WriteFile(file, content, 0o600)
	})
	if err != nil {
		return nil, err
	}
	tree, err := code.Scan(tmp, code.Go, code.TS, code.C)
	if err != nil {
		return nil, err
	}
	direct := map[string][]string{}
	for _, file := range tree.Files {
		parent := path.Dir(file)
		if parent == "." {
			parent = ""
		}
		direct[parent] = append(direct[parent], file)
	}
	for parent, files := range direct {
		if d := r.dirs[parent]; d != nil {
			one := *tree
			one.Files = files
			d.Surface = strings.TrimSpace(strings.ToValidUTF8(one.Surface(parent), "?"))
		}
	}
	return tree.Imports, nil
}

// goMain reports whether a Go file is of package main and declares main.
func goMain(content []byte) bool {
	return bytes.Contains(content, []byte("\nfunc main()")) &&
		(bytes.HasPrefix(content, []byte("package main")) || bytes.Contains(content, []byte("\npackage main")))
}

// depend finds what the build files and the imports say one folder needs of
// another, within a repository and across them.
func (f *Facts) depend(scans []scan) {
	type module struct {
		name, kind string
		at         Place
	}
	var modules []module
	for _, r := range f.Repositories {
		for _, p := range r.Packages {
			if p.Name != "" {
				modules = append(modules, module{p.Name, path.Base(p.Manifest), Place{r.Name, p.Dir}})
			}
		}
	}
	seen := map[[2]Place]bool{}
	add := func(from, to Place, by string) {
		if from != to && !seen[[2]Place{from, to}] {
			seen[[2]Place{from, to}] = true
			f.Dependencies = append(f.Dependencies, Dependency{from, to, by})
		}
	}
	for _, r := range f.Repositories {
		for _, p := range r.Packages {
			for _, dep := range p.Depends {
				for _, m := range modules {
					if m.kind == path.Base(p.Manifest) && m.name == dep {
						add(Place{r.Name, p.Dir}, m.at, r.Name+":"+p.Manifest)
					}
				}
			}
		}
	}
	for _, s := range scans {
		for _, i := range s.imports {
			from := Place{s.repo.Name, folderOf(i.File)}
			var best module
			for _, m := range modules {
				if m.kind == "go.mod" && (i.Spec == m.name || strings.HasPrefix(i.Spec, m.name+"/")) && len(m.name) > len(best.name) {
					best = m
				}
			}
			switch {
			case strings.HasSuffix(i.File, ".go") && best.name != "":
				to := Place{best.at.Repository, path.Join(best.at.Path, strings.TrimPrefix(i.Spec, best.name))}
				to.Path = strings.Trim(to.Path, "/")
				if f.Has(to) {
					add(from, to, from.Repository+":"+i.File)
				}
			case !strings.HasSuffix(i.File, ".go") && i.Target != "" && s.repo.files[i.Target]:
				add(from, Place{s.repo.Name, folderOf(i.Target)}, from.Repository+":"+i.File)
			}
		}
	}
	sort.Slice(f.Dependencies, func(i, j int) bool {
		a, b := f.Dependencies[i], f.Dependencies[j]
		if a.From != b.From {
			return a.From.String() < b.From.String()
		}
		return a.To.String() < b.To.String()
	})
}

func folderOf(file string) string {
	if d := path.Dir(file); d != "." {
		return d
	}
	return ""
}

// cut shortens a text to at most n bytes, between characters.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xc0 == 0x80 {
		n--
	}
	return s[:n] + " [cut]"
}
