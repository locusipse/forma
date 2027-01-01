package cli

// forma project start makes a project of the current folder, puts a prompt in
// its inbox and starts the intake of it. A record in Forma's home, written
// before each thing that is made, and a lock of the folder let a start that was
// cut short go on, with no second project and no second drop.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/project"
)

// promptName is the drop the prompt is kept as. A project has one of this name.
const promptName = "prompt"

// A startRecord is what Forma's home keeps of one folder.
type startRecord struct {
	Folder string `json:"folder"`
	Prompt string `json:"prompt_sha256"`
	Name   string `json:"name"`
	// Project and Drop are "" until they are made.
	Project string `json:"project"`
	Drop    string `json:"drop"`
}

func textDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// startFile is where the record of a folder is.
func startFile(h project.Home, folder string) string {
	return filepath.Join(h.Dir, "start", textDigest([]byte(folder))+".json")
}

func loadStart(file string) (startRecord, error) {
	var r startRecord
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if err != nil {
		return startRecord{}, fmt.Errorf("read what was done for this folder in %s: %w", file, err)
	}
	return r, nil
}

func (r startRecord) save(file string) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(file, data)
}

// What a start that did not end says is there.
const (
	keptRepository = "the Git repository made in this folder is kept"
	keptProject    = "the project is kept"
	keptPrompt     = "the project and the prompt are kept"
)

func startAgain() string {
	return "; run " + formaRun("project start") + " again with the same prompt to go on"
}

func runProjectStart(args []string, out, errw io.Writer) int {
	set := newFlags("project start", "[prompt...]", errw)
	name := set.String("name", "", "the project's name (default: the repository's folder name)")
	file := set.String("file", "", "read the prompt from this `file`")
	maxCost := set.Float64("max-cost", 10, "the most intake may cost, in USD, from 0.05 to 50")
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nRun it in the folder that is to become a project. The prompt is the words given, the file,\n"+
			"or else the standard input. Give a text that starts with a dash, or holds a word that does,\n"+
			"with --file or on standard input. Intake of the prompt starts, as with forma intake.\n"+loopExits)
	}
	words, code, ok := parse(set, args)
	if !ok {
		return code
	}
	named := false
	set.Visit(func(f *flag.Flag) { named = named || f.Name == "name" })
	if named && *name == "" {
		fmt.Fprintln(errw, "forma: --name needs a name")
		return ExitUsage
	}
	if !(*maxCost >= 0.05 && *maxCost <= 50) {
		return fail(errw, errNoLimit)
	}
	prompt, err := promptSource{words: words, file: *file, stdin: stdin, terminal: isTerminal()}.prompt()
	if errors.Is(err, errPromptSources) {
		return fail(errw, err)
	}
	refused := func(err error) int {
		fmt.Fprintln(errw, "forma:", err)
		return ExitProblems
	}
	if err != nil {
		return refused(err)
	}
	if _, err := exec.LookPath("git"); err != nil {
		return unavailable(errw, "git is not installed; nothing was made")
	}
	// From here a stop is taken at a safe point, and no intake is started after
	// one.
	stop, release := signals()
	defer release()
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	if code := canIntake(stop, h, errw); code != ExitOK {
		return code
	}
	s := starting{h: h, name: *name, prompt: prompt, stop: stop, out: out, errw: errw}
	p, drop, err := s.make()
	switch {
	case err != nil:
		return refused(err)
	case stop.Err() != nil:
		return refused(errors.New("stopped; " + keptPrompt + startAgain()))
	}
	said, waits, err := promptState(p, drop)
	if err != nil {
		return refused(fmt.Errorf("%w; %s", err, keptPrompt))
	}
	fmt.Fprintln(out, said)

	given := false
	set.Visit(func(f *flag.Flag) { given = given || f.Name == "max-cost" })
	intake := intakeCommand
	command := ""
	intake.wentOn = &command
	intake.ctx = stop
	intake.told = func(run json.RawMessage, joined bool) (string, string) {
		return tellLimit(out, run, joined, given, *maxCost)
	}
	input := map[string]any{"options": map[string]any{"max_cost_usd": *maxCost}}
	code = intake.run(loopRun{named: p.ID, given: given}, input, func(folder string) error {
		if stop.Err() != nil {
			return errors.New("stopped; nothing was started")
		}
		if !waits {
			return errNothingToStart
		}
		return intakeIdentity(input, folder)
	}, intakeWords, out, errw)
	if code == ExitProblems || code == ExitUsage || code == ExitUnavailable {
		// The one command: that of the failure above, where it named one.
		if command == "" {
			command = "To go on: " + formaRun("intake --project "+project.ShellWord(p.Name))
		}
		fmt.Fprintf(errw, "forma: %s. %s\n", strings.ToUpper(keptPrompt[:1])+keptPrompt[1:], command)
	}
	return code
}

// promptState says where the project's prompt is, and whether intake has a drop
// to work: the prompt, or another that is new.
func promptState(p project.Project, id string) (said string, waits bool, err error) {
	g, _, err := arch.Load(filepath.Join(p.Dir, project.GraphDir))
	if err != nil {
		return "", false, err
	}
	for _, n := range g.Nodes {
		waits = waits || n.Kind == arch.DropKind && n.Manifest.Status == arch.StatusNew
	}
	here := "in project " + p.Name
	drop, err := g.Resolve(id)
	if err != nil {
		return "the prompt is no longer in the inbox " + here, waits, nil
	}
	switch drop.Manifest.Status {
	case arch.StatusNew:
		return "the prompt is in the inbox of project " + p.Name, waits, nil
	case arch.StatusSetAside:
		return "the prompt was set aside " + here, waits, nil
	}
	if open := g.OpenChange(drop); open != nil {
		return fmt.Sprintf("the prompt is already proposed as the change set %s, which waits for your decision: %s",
			open.Path, formaRun("queue --project "+project.ShellWord(p.Name))), waits, nil
	}
	for _, n := range g.Nodes {
		if n.Kind == "proposal" && n.Manifest.From == drop.ID && n.Manifest.Status == arch.StatusAccepted {
			return fmt.Sprintf("the prompt was accepted already, as the change set %s %s", n.Path, here), waits, nil
		}
	}
	return "the prompt was taken in already " + here, waits, nil
}

// tellLimit says what the intake that is shown may cost: this command's limit
// when it started the run, and else the run's own.
func tellLimit(out io.Writer, input json.RawMessage, joined, given bool, asked float64) (progress, lasts string) {
	var run struct {
		Options struct {
			Max float64 `json:"max_cost_usd"`
		} `json:"options"`
	}
	progress, lasts = intakeCommand.progress, intakeCommand.lasts
	if json.Unmarshal(input, &run) != nil || run.Options.Max == 0 {
		fmt.Fprintln(out, "the active intake keeps the limit of cost that it was started with")
		return progress, lasts
	}
	limit := fmt.Sprintf("at most %.2f USD", run.Options.Max)
	switch {
	case !joined:
		fmt.Fprintf(out, "intake of it starts: it costs %s\n", limit)
	case given && run.Options.Max != asked:
		fmt.Fprintf(out, "the active intake costs %s: the --max-cost of %.2f USD given here does not apply\n", limit, asked)
	default:
		fmt.Fprintf(out, "the active intake costs %s\n", limit)
	}
	return progress + "; the run costs " + limit, "It costs " + limit + ". " + lasts
}

// canIntake asks, before anything is made, for what intake will need.
func canIntake(ctx context.Context, h project.Home, errw io.Writer) int {
	asked := intakeCommand
	asked.word = "project start"
	c, code := asked.find(errw)
	if code != ExitOK {
		return code
	}
	if code := asked.ready(ctx, c, h, errw); code != ExitOK {
		return code
	}
	conn, err := c.Connect(ctx)
	if err != nil {
		return asked.centurionFailed(errw, c, err)
	}
	conn.Close()
	return ExitOK
}

// errStarting is another start at work in the folder.
var errStarting = errors.New("another forma project start is at work in this folder")

// starting is one start, up to the drop.
type starting struct {
	h         project.Home
	name      string // as --name gave it, or ""
	prompt    []byte
	stop      context.Context
	out, errw io.Writer
}

// make makes the project of the current folder and drops the prompt into it.
// Everything that can be refused is checked before anything is made.
func (s starting) make() (made project.Project, drop string, err error) {
	var none project.Project
	cwd, err := os.Getwd()
	if err != nil {
		return none, "", fmt.Errorf("find the current folder: %w", err)
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return none, "", err
	}
	place, err := s.h.PlaceOf(s.stop, cwd, userHome)
	if s.stop.Err() != nil {
		return none, "", errors.New("stopped; nothing was made")
	}
	if err != nil {
		return none, "", nothingMade(err)
	}
	file := startFile(s.h, place.Folder)
	unlock, err := lockFile(file+".lock", false)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return none, "", errStarting
	} else if err != nil {
		return none, "", fmt.Errorf("lock this folder: %w", err)
	}
	defer unlock()
	p, r, err := s.check(file, place)
	if s.stop.Err() != nil {
		return none, "", errors.New("stopped; nothing was made")
	}
	if err != nil {
		return none, "", err
	}
	if err := r.save(file); err != nil {
		return none, "", nothingMade(err)
	}
	initialized := ""
	if place.Repository == "" {
		if err := project.Init(place.Folder); err != nil {
			if _, left := os.Lstat(filepath.Join(place.Folder, ".git")); errors.Is(left, fs.ErrNotExist) {
				return none, "", nothingMade(err)
			}
			return none, "", fmt.Errorf("%w; %s%s", err, keptRepository, startAgain())
		}
		fmt.Fprintln(s.out, "made an empty Git repository in this folder, with no commit")
		initialized = "; " + keptRepository
		place.Repository = place.Folder
		if s.stop.Err() != nil {
			return none, "", errors.New("stopped" + initialized + startAgain())
		}
	}
	if p.ID == "" {
		base := filepath.Base(place.Repository)
		as := project.RepositoryName(base)
		if as != base {
			fmt.Fprintf(s.out, "the repository is called %s in the project: no other form of its folder's name is taken\n", as)
		}
		created, code := newProject(s.h, place.Folder, r.Name, as, s.out, s.errw)
		if code != ExitOK {
			return none, "", errors.New("no project was made" + initialized + startAgain())
		}
		p = created
	}
	r.Project = p.ID
	if err := r.save(file); err != nil {
		return none, "", fmt.Errorf("%w; %s%s", err, keptProject, startAgain())
	}
	if s.stop.Err() != nil {
		return none, "", errors.New("stopped; " + keptProject + startAgain())
	}
	if err := s.drop(file, &r, p); err != nil {
		kept := keptProject
		if r.Drop != "" {
			kept = keptPrompt
		}
		return none, "", fmt.Errorf("%w; %s%s", err, kept, startAgain())
	}
	return p, r.Drop, nil
}

// check refuses what cannot be done, and says what there is already: the
// project, with no ID when there is none, and the record to go on with. What it
// writes is only the commit of a drop that an earlier start left uncommitted.
func (s starting) check(file string, place project.Place) (project.Project, startRecord, error) {
	var none project.Project
	if err := s.h.CanCommitProjects(); err != nil {
		return none, startRecord{}, fmt.Errorf("%w; nothing was made", err)
	}
	old, err := loadStart(file)
	if err != nil {
		return none, old, nothingMade(err)
	}
	var holder project.Project
	held := false
	if place.Repository != "" {
		if holder, held, err = s.h.Find(place.Folder); err != nil {
			return none, old, nothingMade(err)
		}
	}
	same := old.Prompt == textDigest(s.prompt)
	if held {
		// It is this command's own when it has the name of the record and, once
		// known, the ID.
		ours := old.Name != "" && holder.Name == old.Name && (old.Project == "" || holder.ID == old.Project)
		if ours && s.name != "" && s.name != holder.Name {
			if same {
				return none, old, fmt.Errorf("this repository is in project %s, which was started with this prompt: "+
					"to go on, run %s without --name; nothing was made", holder.Name, formaRun("project start"))
			}
			ours = false
		}
		switch {
		case ours && same:
			return holder, old, nil
		case ours && old.Project != "":
			r, err := s.otherPrompt(old, holder)
			return holder, r, err
		}
		return none, old, heldBy(holder)
	}
	name := s.name
	if name == "" {
		name = filepath.Base(place.Root())
		if same && old.Name != "" {
			name = old.Name
		}
	}
	if err := s.h.CheckNewName(name); err != nil {
		return none, old, err
	}
	return none, startRecord{Folder: place.Folder, Prompt: textDigest(s.prompt), Name: name}, nil
}

// nothingMade says of a refusal that nothing was made, where it does not
// already.
func nothingMade(err error) error {
	if strings.Contains(err.Error(), "nothing was made") {
		return err
	}
	return fmt.Errorf("%w; nothing was made", err)
}

// addCommands are what a person runs to give a project another text.
func addCommands(p project.Project) string {
	return formaRun("drop --commit "+project.ShellWord(p.Dir)+" -") + ", then " + formaRun("intake --project "+project.ShellWord(p.Name))
}

func heldBy(p project.Project) error {
	return fmt.Errorf("this repository is in project %s; nothing was made. To give it this prompt: %s", p.Name, addCommands(p))
}

// otherPrompt is a prompt other than the one the project of this folder was
// started with. When none was kept, this one is taken; else the first is
// committed and this one refused.
func (s starting) otherPrompt(old startRecord, p project.Project) (startRecord, error) {
	g, _, err := arch.Load(filepath.Join(p.Dir, project.GraphDir))
	if err != nil {
		return old, fmt.Errorf("%w; %s", err, keptProject)
	}
	ref := old.Drop
	if ref == "" {
		ref = promptName
	}
	n, err := g.Resolve(ref)
	if err != nil || n.Kind != arch.DropKind {
		if old.Drop != "" {
			return old, heldBy(p)
		}
		old.Prompt = textDigest(s.prompt)
		return old, nil
	}
	if old.Drop == "" {
		if text, err := n.Prose(); err != nil || textDigest([]byte(text)) != old.Prompt {
			return old, heldBy(p) // not the one this command dropped
		}
	}
	if err := commitPrompt(p, n.ID); err != nil {
		return old, fmt.Errorf("%w; %s", err, keptPrompt)
	}
	return old, fmt.Errorf("this repository is in project %s, and the first prompt was added to it; this one was not. "+
		"To give it this prompt: %s", p.Name, addCommands(p))
}

func commitPrompt(p project.Project, id string) error {
	_, err := keepNamed(p.Dir, filepath.Join(p.Dir, project.GraphDir), id, "Drop: "+promptName)
	return err
}

// drop puts the prompt in the project's inbox, once, and commits it there.
func (s starting) drop(file string, r *startRecord, p project.Project) error {
	if err := canAccept(p.Dir); err != nil {
		return err
	}
	// Held from reading the graph to the commit, as forma drop --commit does.
	unlock, err := s.h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	defer project.HoldSignals()()
	g, _, err := arch.Load(filepath.Join(p.Dir, project.GraphDir))
	if err != nil {
		return err
	}
	if r.Drop == "" {
		n, err := g.Resolve(promptName)
		if err == nil && n.Kind == arch.DropKind {
			// One that was there already has to be this prompt.
			if text, err := n.Prose(); err != nil || text != string(s.prompt) {
				return fmt.Errorf("the project holds another text as the drop %s (%s); this prompt was not added. To give it this prompt: %s",
					promptName, n.ID, addCommands(p))
			}
			r.Drop = n.ID
		} else if r.Drop, _, err = g.AddDrop(promptName, "", s.prompt); err != nil {
			return err
		}
		if err := r.save(file); err != nil {
			return err
		}
	} else if _, err := g.Resolve(r.Drop); err != nil {
		return nil // taken out of the graph since
	}
	return commitPrompt(p, r.Drop)
}
