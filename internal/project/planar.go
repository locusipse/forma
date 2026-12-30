package project

// Planar, when it is installed, keeps a registry of this machine's projects:
// where their folders and repositories are. Forma tells it what it knows and
// asks it where things are, through its command line and nothing else. Forma's
// own files stay complete, so that every command works without Planar: a
// Planar that fails is reported once and then left alone.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/settings"
)

// PlanarVariable names the Planar executable by an absolute path. Empty or
// "off" turns Planar off. Unset, the planar setting of the home says the same,
// and with none "planar" is looked for on PATH.
const PlanarVariable = "FORMA_PLANAR"

// PlanarTimeout bounds one call of Planar. Tests shorten it.
var PlanarTimeout = 5 * time.Second

// The version of Planar's JSON documents that Forma reads.
const planarContract = 1

// A planar is one command's connection to the program.
type planar struct {
	program string
	warn    io.Writer
	reading bool // nothing is told and nothing is written
	once    sync.Once
	said    map[string]bool

	off      bool   // it failed: it is not called again
	registry string // the registry's ID, "" while it has no database
	projects map[string]planarProject
}

type planarProject struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Folder       string             `json:"folder"`
	Repositories []planarRepository `json:"repositories"`
}

type planarRepository struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (p planarProject) path(name string) string {
	for _, r := range p.Repositories {
		if r.Name == name {
			return r.Path
		}
	}
	return ""
}

// A refusal is Planar's answer that it will not do what it was asked.
type planarRefusal struct {
	code   string
	path   string // with RepositoryHeld: the path that is held
	holder Project
}

func (r *planarRefusal) Error() string { return "planar refused: " + r.code }

// The refusals that are about one request. Any other failure is of Planar.
var requestRefusals = []string{"RepositoryHeld", "DuplicateRepository", "InvalidRepository",
	"InvalidProject", "InvalidUtf8", "UnknownProject"}

var errPlanarOff = errors.New("planar is not used")

// WithPlanar returns the home joined to Planar, when one is found. What the
// person needs to know about it goes to warn.
func (h Home) WithPlanar(warn io.Writer) Home {
	program, set := os.LookupEnv(PlanarVariable)
	p := &planar{warn: warn, said: map[string]bool{}}
	var unusable error
	if !set {
		program, unusable = settings.Value(h.Dir, settings.Planar)
		set = program != ""
	}
	switch {
	case unusable != nil:
		// The file may say off: nothing is run in its place.
		p.fail(unusable.Error())
	case set && (program == "" || program == settings.Off):
		return h
	case set:
		p.program = program
		if !strings.HasPrefix(program, "/") {
			p.fail(fmt.Sprintf("%s must be an absolute path or off, not %q", PlanarVariable, program))
		}
	default:
		found, err := exec.LookPath("planar")
		if err != nil {
			return h
		}
		p.program = found
	}
	h.planar = p
	return h
}

// ReadingPlanar is WithPlanar for a caller that only reads: it asks Planar
// where the project folders are, and tells it and writes nothing.
func (h Home) ReadingPlanar(warn io.Writer) Home {
	h = h.WithPlanar(warn)
	if h.planar != nil {
		h.planar.reading = true
	}
	return h
}

// NotInPlanar are those of the projects that Planar's registry does not have.
// there is false when this home tells no Planar.
func (h Home) NotInPlanar(ids []string) (missing []string, there bool, err error) {
	if h.planar == nil {
		return nil, false, nil
	}
	if h.planar.off {
		return nil, true, errPlanarOff
	}
	if err := h.planar.list(); err != nil {
		return nil, true, err
	}
	for _, id := range ids {
		if _, ok := h.planar.projects[id]; !ok {
			missing = append(missing, id)
		}
	}
	return missing, true, nil
}

func (h Home) asksPlanar() bool { return h.planar != nil && !h.planar.off }

// safe quotes a text that would not print as one plain line: what Planar holds
// was told by any program.
func safe(text string) string {
	if utf8.ValidString(text) && strings.IndexFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) < 0 {
		return text
	}
	return strconv.Quote(text)
}

// say prints a line about Planar, each once.
func (p *planar) say(message string) {
	if !p.said[message] {
		p.said[message] = true
		fmt.Fprintln(p.warn, "forma: planar:", message)
	}
}

// fail reports why Planar cannot be used and stops using it.
func (p *planar) fail(why string) {
	p.off = true
	p.say(why + "; using Forma's own files (" + PlanarVariable + "=off turns Planar off)")
}

// unknown is fail for a document that is not the one that was asked for.
func (p *planar) unknown() error {
	p.fail(p.program + " gave an answer that Forma does not know")
	return errPlanarOff
}

// call runs one command of Planar and reads its document into into. A refusal
// of the request is returned; any other failure is reported here.
func (p *planar) call(into any, args ...string) error {
	if p.off {
		return errPlanarOff
	}
	ctx, cancel := context.WithTimeout(context.Background(), PlanarTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.program, append(args, "--json")...)
	// Its own process group: an interrupt that Forma holds does not reach it,
	// and what it started ends with it when it is too slow.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()

	var document struct {
		Version int    `json:"version"`
		Error   string `json:"error"`
		Path    string `json:"path"`
		HeldBy  struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"held_by"`
	}
	read := json.Unmarshal(out.Bytes(), &document)
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		p.fail(fmt.Sprintf("%s did not answer within %s", p.program, PlanarTimeout))
	case errors.As(err, &exit) && exit.ExitCode() == 2:
		p.fail(p.program + " has no registry of projects, or not this command: upgrade it")
	case err != nil && read == nil && slices.Contains(requestRefusals, document.Error):
		return &planarRefusal{document.Error, document.Path, Project{ID: document.HeldBy.ID, Name: document.HeldBy.Name}}
	case err != nil:
		why := document.Error
		if why == "" {
			why = err.Error()
		}
		p.fail(p.program + " failed: " + safe(why))
	case read != nil || document.Version != planarContract:
		return p.unknown()
	default:
		if err := json.Unmarshal(out.Bytes(), into); err != nil {
			return p.unknown()
		}
		return nil
	}
	return errPlanarOff
}

// list reads the whole registry.
func (p *planar) list() error {
	var answer struct {
		Registry string          `json:"registry"`
		Projects []planarProject `json:"projects"`
	}
	if err := p.call(&answer, "project", "list"); err != nil {
		return err
	}
	if answer.Projects == nil {
		return p.unknown()
	}
	p.registry, p.projects = answer.Registry, map[string]planarProject{}
	for _, project := range answer.Projects {
		p.projects[project.ID] = project
	}
	return nil
}

// planarFolders is the project folders of Forma's that Planar knows, wherever
// they are, by name. A folder of another program, or one whose manifest does
// not have the ID, is none.
func (h Home) planarFolders() []stored {
	if h.planar == nil {
		return nil
	}
	var out []stored
	for _, p := range h.planar.projects {
		if m, err := readManifest(p.Folder); err == nil && m.ID == p.ID {
			out = append(out, stored{p.Folder, m})
		}
	}
	slices.SortFunc(out, func(a, b stored) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out
}

// planar.json: what Forma and Planar last agreed on. It tells which of them
// changed a path since.
type planarState struct {
	Forma    string `json:"forma"`
	Version  int    `json:"version"`
	Registry string `json:"registry"`
	// The paths of the repositories, by project ID and repository name.
	Projects map[string]map[string]string `json:"projects"`
}

const planarForma = "planar"

// readState is what was agreed with this registry: nothing for another one, or
// when the file cannot be read, as it holds nothing that is not found again.
func (h Home) readState() planarState {
	var s planarState
	src, err := os.ReadFile(h.planarFile())
	if err != nil || json.Unmarshal(src, &s) != nil || s.Forma != planarForma || s.Version != version ||
		s.Registry != h.planar.registry || s.Projects == nil {
		return planarState{planarForma, version, h.planar.registry, map[string]map[string]string{}}
	}
	return s
}

func (h Home) writeState(s planarState) {
	if s.Registry == "" {
		return
	}
	if err := writeJSON(h.planarFile(), s); err != nil {
		h.planar.say(err.Error())
	}
}

// samePath reports that two paths are one, however they are spelled.
func samePath(a, b string) bool { return a == b || a != "" && b != "" && sameFile(a, b) }

// Sync brings Forma's files and Planar into agreement, once for a command:
// Planar is told what it does not know or what Forma changed, and the paths it
// corrected are recorded. It reports nothing when there is no Planar.
func (h Home) Sync() {
	if h.planar != nil {
		h.planar.once.Do(h.sync)
	}
}

// sync is called with the home not locked.
func (h Home) sync() {
	p := h.planar
	// Without git, every repository would look gone.
	if _, err := exec.LookPath("git"); err != nil || p.off {
		return
	}
	if p.reading {
		_ = p.list() // said by call
		return
	}
	// A home that is not there is made only for something to record.
	if _, err := os.Stat(h.Dir); err != nil && (p.list() != nil || len(h.planarFolders()) == 0) {
		return
	}
	unlock, err := h.lock()
	if err != nil {
		return
	}
	defer unlock()
	// Read under the lock: another command of Forma's may have told a change.
	if p.list() != nil {
		return
	}
	h.takeBack()
	c, err := h.scan()
	if err != nil || len(c.projects) == 0 {
		return
	}
	b, err := h.readBindings()
	if err != nil {
		return // the command reports it
	}
	before := slices.Clone(b.Repositories)
	state := h.readState()
	agreed := false
	for _, s := range c.projects {
		if p.off {
			break
		}
		agreed = h.reconcile(s, &b, &state) || agreed
	}
	if !slices.Equal(before, b.Repositories) {
		if err := h.writeBindings(b); err != nil {
			p.say(err.Error())
			return
		}
	}
	if !agreed {
		return
	}
	if state.Registry == "" { // the first project made the database
		if p.list() != nil {
			return
		}
		state.Registry = p.registry
	}
	h.writeState(state)
}

// pick is the path of a repository where Forma records mine, Planar holds
// theirs and both last agreed on was. What Forma changed since wins; else
// Planar does.
func pick(mine, theirs, was string, agreed bool) string {
	live := func(path string) bool {
		_, ok := at(path)
		return ok
	}
	switch {
	case agreed && mine != "" && !samePath(mine, was):
		return mine
	case theirs == "":
		return mine
	case mine == "":
		return theirs
	case samePath(mine, theirs):
		return mine
	case agreed && !samePath(theirs, was):
		return theirs
	case !live(theirs) && live(mine): // they never agreed: a path that is there
		return mine
	}
	return theirs
}

// reconcile does Sync for one project, and reports whether state changed.
func (h Home) reconcile(s stored, b *bindings, state *planarState) bool {
	theirs, registered := h.planar.projects[s.ID]
	was, known := state.Projects[s.ID]
	want := map[string]string{}
	changed, tell := false, false
	for _, r := range s.Repositories {
		mine := b.path(s.ID, r.Name)
		old, agreed := was[r.Name]
		want[r.Name] = pick(mine, theirs.path(r.Name), old, agreed)
		if mine != "" && (!agreed || !samePath(mine, old)) {
			changed = true
			tell = tell || !samePath(want[r.Name], theirs.path(r.Name))
		}
	}
	if !registered {
		// One that was told and is gone was forgotten there: it stays so
		// until Forma changes it.
		if known && !changed {
			return false
		}
		tell = true
	} else {
		tell = tell || theirs.Name != s.Name || !samePath(theirs.Folder, s.dir)
		for _, r := range theirs.Repositories { // the manifest says which there are
			tell = tell || !s.has(r.Name)
		}
	}
	if tell {
		reply, err := h.tell(s, want, "")
		if err != nil {
			return false
		}
		for name := range want {
			// A repository that was refused is not in the reply.
			if path := reply.path(name); path != "" {
				want[name] = path
			}
		}
	}
	for name, path := range want {
		if path == "" {
			delete(want, name)
		} else if !samePath(path, b.path(s.ID, name)) {
			b.set(s.ID, name, path)
		}
	}
	if known && maps.Equal(was, want) {
		return false
	}
	state.Projects[s.ID] = want
	return true
}

// tell tells Planar a project with the paths of its repositories. A refusal of
// claimed, the path that is being added, is a HeldError. Another path that
// Planar holds for another project is left out, and said.
func (h Home) tell(s stored, paths map[string]string, claimed string) (planarProject, error) {
	p := h.planar
	paths = maps.Clone(paths)
	for {
		args := []string{"project", "tell", s.ID, "--folder", s.dir, "--name", s.Name}
		for _, r := range s.Repositories {
			spec := r.Name
			if path := paths[r.Name]; path != "" {
				spec += "=" + path
			}
			args = append(args, "--repo", spec)
		}
		var answer struct {
			Project planarProject `json:"project"`
		}
		err := p.call(&answer, args...)
		if err == nil && answer.Project.ID != s.ID {
			err = p.unknown()
		}
		var refused *planarRefusal
		if !errors.As(err, &refused) {
			if err == nil {
				p.projects[s.ID] = answer.Project
			}
			return answer.Project, err
		}
		if refused.code == "RepositoryHeld" {
			if claimed != "" && samePath(refused.path, claimed) {
				return planarProject{}, &HeldError{Project: refused.holder, Path: claimed, ByPlanar: true}
			}
			name := ""
			for _, r := range s.Repositories {
				if path := paths[r.Name]; path != "" && samePath(path, refused.path) {
					name = r.Name
				}
			}
			if name != "" {
				p.say(fmt.Sprintf("the repository %s of project %s is not recorded there: it holds %s for project %s (%s)",
					safe(name), safe(s.Name), safe(paths[name]), safe(refused.holder.Name), safe(refused.holder.ID)))
				delete(paths, name)
				continue
			}
		}
		p.say(fmt.Sprintf("project %s is not recorded there: %s", safe(s.Name), safe(refused.code)))
		return planarProject{}, err
	}
}

// pathsOf is the recorded paths of a project's repositories.
func pathsOf(s stored, b bindings) map[string]string {
	out := map[string]string{}
	for _, r := range s.Repositories {
		if path := b.path(s.ID, r.Name); path != "" {
			out[r.Name] = path
		}
	}
	return out
}

// claim tells Planar what a change is about to make of a project, before
// anything is written: only a repository that another project holds refuses
// the change. The home is locked.
func (h Home) claim(s stored, paths map[string]string, claimed string) error {
	if !h.asksPlanar() {
		return nil
	}
	reply, err := h.tell(s, paths, claimed)
	var held *HeldError
	if errors.As(err, &held) {
		return held
	}
	if err != nil || h.planar.registry == "" && h.planar.list() != nil {
		return nil
	}
	state := h.readState()
	told := map[string]string{}
	for _, r := range reply.Repositories {
		told[r.Name] = r.Path
	}
	state.Projects[s.ID] = told
	h.writeState(state)
	return nil
}

// unclaim takes a claim back after its change failed: Planar is told the
// project as it was, or forgets one that was not made.
func (h Home) unclaim(s stored, paths map[string]string, made bool) {
	if !h.asksPlanar() {
		return
	}
	if made {
		var answer struct{}
		_ = h.planar.call(&answer, "project", "forget", s.ID) // said by call
		delete(h.planar.projects, s.ID)
		state := h.readState()
		delete(state.Projects, s.ID)
		h.writeState(state)
		return
	}
	_ = h.claim(s, paths, "")
}

// which asks Planar which project a directory belongs to, and where the
// repository that holds it is. ok is false when Planar names none.
func (h Home) which(dir string) (id, project string, r planarRepository, ok bool) {
	var answer struct {
		Project    *planarProject    `json:"project"`
		Repository *planarRepository `json:"repository"`
	}
	if !h.asksPlanar() || h.planar.call(&answer, "which", dir) != nil || answer.Project == nil || answer.Repository == nil {
		return "", "", planarRepository{}, false
	}
	return answer.Project.ID, answer.Project.Name, *answer.Repository, true
}

// record keeps the path of one repository that Planar answered.
func (h Home) record(project, name, path string) (bindings, error) {
	unlock, err := h.lock()
	if err != nil {
		return bindings{}, err
	}
	defer unlock()
	b, err := h.readBindings()
	if err != nil {
		return b, err
	}
	b.set(project, name, path)
	if err := h.writeBindings(b); err != nil {
		return b, err
	}
	if h.planar.registry != "" {
		state := h.readState()
		if state.Projects[project] == nil {
			state.Projects[project] = map[string]string{}
		}
		state.Projects[project][name] = path
		h.writeState(state)
	}
	return b, nil
}

// A pendingClaim is a project that Planar is told of before its folder is
// made.
type pendingClaim struct {
	ID     string `json:"id"`
	Folder string `json:"folder"`
}

// pend records that s is about to be told. The home is locked.
func (h Home) pend(s stored) error {
	if !h.asksPlanar() {
		return nil
	}
	return writeJSON(h.pendingFile(), pendingClaim{s.ID, s.dir})
}

// unpend drops the record of a command that got to an end: unless Planar
// stopped answering and may hold a claim for a folder that is not there. A
// record of another project stays for takeBack.
func (h Home) unpend(s stored) {
	var c pendingClaim
	if src, err := os.ReadFile(h.pendingFile()); err != nil || json.Unmarshal(src, &c) == nil && c.ID != s.ID {
		return
	}
	if _, err := os.Lstat(s.dir); err == nil || h.asksPlanar() {
		_ = os.Remove(h.pendingFile())
	}
}

// takeBack has Planar forget a project whose creation was killed before its
// folder was made. The home is locked, so no creation is under way.
func (h Home) takeBack() {
	var c pendingClaim
	src, err := os.ReadFile(h.pendingFile())
	if err != nil || json.Unmarshal(src, &c) != nil {
		return
	}
	m, err := readManifest(c.Folder)
	_, there := os.Lstat(c.Folder)
	if errors.Is(there, fs.ErrNotExist) || err == nil && m.ID != c.ID {
		// Told of another folder since, the project was made and has moved.
		if theirs, known := h.planar.projects[c.ID]; known && !samePath(theirs.Folder, c.Folder) {
			_ = os.Remove(h.pendingFile())
			return
		} else if known {
			var answer struct{}
			if h.planar.call(&answer, "project", "forget", c.ID) != nil {
				return // said by call; tried again later
			}
			delete(h.planar.projects, c.ID)
		}
		state := h.readState()
		delete(state.Projects, c.ID)
		h.writeState(state)
	}
	_ = os.Remove(h.pendingFile())
}

// tellLinks tells Planar all that a project requires, one entry per other
// project: the most versions any link is behind, unknown when one is, and
// whether all resolve. The home is locked.
func (h Home) tellLinks(project Project) {
	if !h.asksPlanar() {
		return
	}
	g, err := graphOf(project)
	if err != nil {
		return
	}
	type link struct {
		behind  int
		unknown bool
		broken  bool
	}
	all := map[string]link{}
	for _, l := range h.sources().statuses(g) {
		if l.OtherProject == project.ID {
			continue
		}
		sum := all[l.OtherProject]
		if l.VersionsBehind == nil {
			sum.unknown = true
		} else {
			sum.behind = max(sum.behind, *l.VersionsBehind)
		}
		sum.broken = sum.broken || !l.Resolves
		all[l.OtherProject] = sum
	}
	// A project that Planar does not know is told first.
	if _, ok := h.planar.projects[project.ID]; !ok {
		c, err := h.scan()
		if err != nil {
			return
		}
		b, err := h.readBindings()
		if err != nil {
			return
		}
		s, ok := c.byID(project.ID)
		if !ok || h.claim(s, pathsOf(s, b), "") != nil || h.planar.off {
			return
		}
	}
	args := []string{"project", "tell-links", project.ID}
	for _, id := range slices.Sorted(maps.Keys(all)) {
		l := all[id]
		spec := id + "=unknown"
		if !l.unknown {
			spec = fmt.Sprintf("%s=%d", id, l.behind)
		}
		if l.broken {
			spec += ",broken"
		}
		args = append(args, "--requires", spec)
	}
	var answer struct{}
	var refused *planarRefusal
	if err := h.planar.call(&answer, args...); errors.As(err, &refused) {
		h.planar.say(fmt.Sprintf("the links of project %s are not recorded there: %s", safe(project.Name), safe(refused.code)))
	}
}
