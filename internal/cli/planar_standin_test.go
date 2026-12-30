package cli

// A stand-in for Planar that keeps to its documented contract, as far as Forma
// uses it. It is this test binary, run under the name "planar". It keeps its
// registry and a log of its calls in PLANAR_HOME. STANDIN_PLANAR makes it
// fail: "old", "garbage", "empty", "slow" or "busy".

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "planar" {
		os.Exit(standIn(os.Args[1:]))
	}
	if os.Getenv(asForma) != "" {
		// The stand-in kills this process, and no other, when it is told.
		os.Unsetenv(asForma)
		os.Setenv(killOnTell, strconv.Itoa(os.Getpid()))
		os.Exit(Run(os.Args[1:], os.Stdout, os.Stderr))
	}
	// No test meets the person's Planar: it is off, and a test that turns it
	// on finds a home that is not the person's.
	os.Setenv("FORMA_PLANAR", "off")
	planarHome, err := os.MkdirTemp("", "planar-home-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("PLANAR_HOME", planarHome)
	code := m.Run()
	os.RemoveAll(planarHome)
	os.Exit(code)
}

// With asForma set the test binary is forma; killOnTell is the process that the
// stand-in kills after a tell.
const (
	asForma    = "STANDIN_AS_FORMA"
	killOnTell = "STANDIN_KILL"
)

type standRepo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Present bool   `json:"present"`
}

type standNeed struct {
	Project  string `json:"project"`
	Behind   *int   `json:"versions_behind"`
	Resolves bool   `json:"resolves"`
}

type standProject struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Folder       string      `json:"folder"`
	Repositories []standRepo `json:"repositories"`
	Requires     []standNeed `json:"requires"`
}

type standRegistry struct {
	ID       string          `json:"registry"`
	Projects []*standProject `json:"projects"`
}

func (r *standRegistry) find(id string) *standProject {
	for _, p := range r.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func gitAsk(dir, option string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", option).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func top(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if t := gitAsk(path, "--show-toplevel"); t != "" {
		return t
	}
	return path
}

func oneRepository(a, b string) bool {
	if a == b {
		return true
	}
	x := gitAsk(a, "--git-common-dir")
	return x != "" && x == gitAsk(b, "--git-common-dir")
}

func standIn(args []string) int {
	home := os.Getenv("PLANAR_HOME")
	args = slices.DeleteFunc(args, func(a string) bool { return a == "--json" })
	if f, err := os.OpenFile(filepath.Join(home, "calls.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
	}
	refuse := func(code string, more map[string]any) int {
		doc := map[string]any{"version": 1, "error": code}
		for k, v := range more {
			doc[k] = v
		}
		json.NewEncoder(os.Stdout).Encode(doc)
		fmt.Fprintln(os.Stderr, "error: planar: "+code)
		return 1
	}
	switch os.Getenv("STANDIN_PLANAR") {
	case "old":
		fmt.Fprintf(os.Stderr, "error: unknown subcommand (got %s) [in: planar]\n", args[0])
		return 2
	case "garbage":
		fmt.Println("hello")
		return 0
	case "empty":
		fmt.Println(`{"version":1}`)
		return 0
	case "slow":
		time.Sleep(time.Minute)
		return 1
	case "busy":
		return refuse("Database", nil)
	}

	file := filepath.Join(home, "registry.json")
	reg := &standRegistry{}
	if src, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(src, reg); err != nil {
			return refuse("Database", nil)
		}
	}
	save := func() {
		if reg.ID == "" {
			reg.ID = strconv.FormatInt(time.Now().UnixNano(), 16)
		}
		src, _ := json.Marshal(reg)
		os.WriteFile(file, src, 0o600)
	}
	answer := func(member string, value any) int {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"version": 1, member: value})
		return 0
	}
	present := func(p *standProject) *standProject {
		for i := range p.Repositories {
			p.Repositories[i].Present = exists(p.Repositories[i].Path)
		}
		return p
	}
	flags := func(rest []string) map[string][]string {
		out := map[string][]string{}
		for i := 0; i+1 < len(rest); i += 2 {
			out[rest[i]] = append(out[rest[i]], rest[i+1])
		}
		return out
	}
	holder := func(id, path string) *standProject {
		for _, p := range reg.Projects {
			if p.ID != id && slices.ContainsFunc(p.Repositories, func(r standRepo) bool { return oneRepository(r.Path, path) }) {
				return p
			}
		}
		return nil
	}
	held := func(by *standProject, path string) int {
		return refuse("RepositoryHeld", map[string]any{"held_by": map[string]any{"id": by.ID, "name": by.Name}, "path": path})
	}

	if args[0] == "which" {
		dir, _ := filepath.EvalSymlinks(args[1])
		var found *standProject
		var repo standRepo
		for _, p := range reg.Projects {
			for _, r := range p.Repositories {
				if (dir == r.Path || strings.HasPrefix(dir, r.Path+"/")) && len(r.Path) > len(repo.Path) {
					found, repo = p, r
				}
			}
		}
		if t := gitAsk(dir, "--show-toplevel"); t != "" && len(repo.Path) < len(t) {
			for _, p := range reg.Projects {
				for _, r := range p.Repositories {
					if oneRepository(r.Path, t) {
						found, repo = p, r
					}
				}
			}
		}
		doc := map[string]any{"version": 1, "directory": dir, "project": nil, "repository": nil, "moved_from": nil}
		if found != nil {
			doc["project"], doc["repository"] = present(found), repo
		}
		json.NewEncoder(os.Stdout).Encode(doc)
		return 0
	}
	if args[0] != "project" {
		return 2
	}
	switch args[1] {
	case "list":
		out := []*standProject{}
		for _, p := range reg.Projects {
			out = append(out, present(p))
		}
		var id any
		if reg.ID != "" {
			id = reg.ID
		}
		json.NewEncoder(os.Stdout).Encode(map[string]any{"version": 1, "registry": id, "projects": out})
		return 0
	}
	id := args[2]
	if args[1] == "repo" { // project repo set ID NAME PATH
		id = args[3]
	}
	p := reg.find(id)
	switch args[1] {
	case "tell":
		f := flags(args[3:])
		next := &standProject{ID: id, Folder: top(f["--folder"][0])}
		if p != nil {
			next.Name, next.Requires = p.Name, p.Requires
		}
		if n := f["--name"]; n != nil {
			next.Name = n[0]
		}
		for _, spec := range f["--repo"] {
			name, path, told := strings.Cut(spec, "=")
			current := ""
			if p != nil {
				for _, r := range p.Repositories {
					if r.Name == name {
						current = r.Path
					}
				}
			}
			if told {
				path = top(path)
				if !exists(path) && current != "" && exists(current) {
					path = current
				}
			} else if path = current; path == "" {
				continue
			}
			if by := holder(id, path); by != nil {
				return held(by, path)
			}
			next.Repositories = append(next.Repositories, standRepo{Name: name, Path: path})
		}
		if p == nil {
			reg.Projects = append(reg.Projects, next)
		} else {
			*p = *next
		}
		save()
		if os.Getenv(killOnTell) == strconv.Itoa(os.Getppid()) {
			syscall.Kill(os.Getppid(), syscall.SIGKILL)
			return 1
		}
		return answer("project", present(next))
	case "add":
		if p != nil {
			return refuse("ProjectExists", nil)
		}
		f := flags(args[3:])
		p = &standProject{ID: id, Folder: f["--folder"][0]}
		reg.Projects = append(reg.Projects, p)
		save()
		return answer("project", p)
	}
	if p == nil {
		return refuse("UnknownProject", nil)
	}
	switch args[1] {
	case "show":
		return answer("project", present(p))
	case "forget":
		reg.Projects = slices.DeleteFunc(reg.Projects, func(o *standProject) bool { return o == p })
		save()
		return answer("forgotten", id)
	case "update":
		f := flags(args[3:])
		if v := f["--folder"]; v != nil {
			p.Folder = top(v[0])
		}
		if v := f["--name"]; v != nil {
			p.Name = v[0]
		}
	case "repo":
		name, path := args[4], top(args[5])
		if by := holder(p.ID, path); by != nil {
			return held(by, path)
		}
		p.Repositories = slices.DeleteFunc(p.Repositories, func(r standRepo) bool { return r.Name == name })
		p.Repositories = append(p.Repositories, standRepo{Name: name, Path: path})
	case "tell-links":
		p.Requires = nil
		for _, spec := range flags(args[3:])["--requires"] {
			other, state, _ := strings.Cut(spec, "=")
			behind, broken, _ := strings.Cut(state, ",")
			need := standNeed{Project: other, Resolves: broken != "broken"}
			if n, err := strconv.Atoi(behind); err == nil {
				need.Behind = &n
			}
			p.Requires = append(p.Requires, need)
		}
	default:
		return 2
	}
	save()
	return answer("project", present(p))
}
