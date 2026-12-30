package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/locusipse/forma/internal/folder"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
)

// isTerminal reports whether forma . has someone to ask. Tests replace it.
var isTerminal = func() bool { return terminal(os.Stdin) }

func projectUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: forma project new [--name N] [--as REPO] [dir]")
	fmt.Fprintln(w, "       forma project start [--name N] [--max-cost USD] [--file FILE | prompt...]")
	fmt.Fprintln(w, "       forma project add [--as REPO] <project> [dir]")
	fmt.Fprintln(w, "       forma project list [--json]")
	fmt.Fprintln(w, "       forma project open [--no-open] [--port N] [--page DIR] <project>")
	fmt.Fprintln(w, "       forma project version <project> [MAJOR.MINOR.PATCH]")
	fmt.Fprintln(w, "       forma project scan [--json] <folder of repositories>")
	fmt.Fprintln(w, "       forma project make [--try] <folder of repositories> <file | ->")
	fmt.Fprintln(w, "       forma project onboard [--max-cost USD] [folder of repositories]")
}

// runProject creates, extends, lists, opens and versions the projects of Forma's home.
func runProject(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		projectUsage(errw)
		return ExitUsage
	}
	switch args[0] {
	case "new":
		return runProjectNew(args[1:], out, errw)
	case "add":
		return runProjectAdd(args[1:], out, errw)
	case "list":
		return runProjectList(args[1:], out, errw)
	case "scan":
		return runProjectScan(args[1:], out, errw)
	case "make":
		return runProjectMake(args[1:], out, errw)
	case "start":
		return runProjectStart(args[1:], out, errw)
	case "onboard":
		return runProjectOnboard(args[1:], out, errw)
	case "open":
		return runProjectOpen(args[1:], out, errw)
	case "version":
		return runProjectVersion(args[1:], out, errw)
	case "-h", "--help", "help":
		projectUsage(out)
		return ExitOK
	}
	fmt.Fprintf(errw, "forma: unknown project command %q\n\n", args[0])
	projectUsage(errw)
	return ExitUsage
}

// openHome is Forma's home for a command about projects, with Planar when there
// is one.
func openHome(errw io.Writer) (project.Home, error) {
	h, err := project.DefaultHome()
	if err != nil {
		return h, err
	}
	return h.WithPlanar(errw), nil
}

// refuse reports an error of a command about projects.
func refuse(errw io.Writer, err error) int {
	var held *project.HeldError
	switch {
	case errors.As(err, &held):
		fmt.Fprintln(errw, "forma:", err)
		return ExitProblems
	case errors.Is(err, project.ErrNoRepository):
		fmt.Fprintln(errw, "forma: a project needs a git repository:", err)
		return ExitProblems
	}
	return fail(errw, err)
}

func runProjectNew(args []string, out, errw io.Writer) int {
	set := newFlags("project new", "[dir]", errw)
	name := set.String("name", "", "the project's name (default: the repository's folder name)")
	as := set.String("as", "", "the repository's name in the project (default: its folder name)")
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		set.Usage()
		return ExitUsage
	}
	dir := "."
	if len(pos) == 1 {
		dir = pos[0]
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	_, code = newProject(h, dir, *name, *as, out, errw)
	return code
}

func newProject(h project.Home, dir, name, as string, out, errw io.Writer) (project.Project, int) {
	p, err := h.Create(dir, name, as)
	if errors.Is(err, project.ErrBadName) {
		err = fmt.Errorf("%w; give one with forma project new --name <name> --as <repository>", err)
	}
	if err != nil {
		return p, refuse(errw, err)
	}
	warnBroken(h, errw)
	fmt.Fprintf(out, "started project %s (%s) in %s\n", p.Name, p.ID, p.Dir)
	for _, r := range p.Repositories {
		fmt.Fprintf(out, "repository %s: %s\n", r.Name, r.Path)
	}
	return p, ExitOK
}

func runProjectAdd(args []string, out, errw io.Writer) int {
	set := newFlags("project add", "<project> [dir]", errw)
	as := set.String("as", "", "the repository's name in the project (default: its folder name)")
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) < 1 || len(pos) > 2 {
		set.Usage()
		return ExitUsage
	}
	dir := "."
	if len(pos) == 2 {
		dir = pos[1]
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	_, code = addRepository(h, pos[0], dir, *as, out, errw)
	return code
}

func addRepository(h project.Home, ref, dir, as string, out, errw io.Writer) (project.Project, int) {
	res, err := h.Add(ref, dir, as)
	if errors.Is(err, project.ErrBadName) {
		err = fmt.Errorf("%w; give one with forma project add --as <repository>", err)
	}
	if err != nil {
		return project.Project{}, refuse(errw, err)
	}
	warnBroken(h, errw)
	p := res.Project
	switch res.Outcome {
	case project.Added:
		fmt.Fprintf(out, "added repository %s to project %s (%s)\n", res.Name, p.Name, p.ID)
	case project.Bound:
		fmt.Fprintf(out, "recorded where repository %s of project %s (%s) is on this machine\n", res.Name, p.Name, p.ID)
	case project.Already:
		fmt.Fprintf(out, "project %s (%s) already has this repository as %s: nothing changed\n", p.Name, p.ID, res.Name)
	}
	return p, ExitOK
}

// runProjectVersion reports a project's version and the next one, or sets it.
func runProjectVersion(args []string, out, errw io.Writer) int {
	set := newFlags("project version", "<project> [MAJOR.MINOR.PATCH]", errw)
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) < 1 || len(pos) > 2 {
		set.Usage()
		return ExitUsage
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	if len(pos) == 2 {
		p, err := h.SetVersion(pos[0], pos[1])
		if err != nil {
			return fail(errw, err)
		}
		fmt.Fprintf(out, "project %s (%s) is at version %s\n", p.Name, p.ID, p.Version)
		return ExitOK
	}
	r, err := h.VersionReport(pos[0])
	if err != nil {
		return fail(errw, err)
	}
	current := r.Current
	if current == "" {
		current = "none"
	}
	fmt.Fprintf(out, "version: %s\n", current)
	if r.Unknown {
		fmt.Fprintf(out, "the commit that set version %s is not in the history of the project folder, which is shallow: nothing is compared and no version is proposed\n", current)
		fmt.Fprintf(out, "fetch the whole history: git -C %s fetch --unshallow\n", r.Project.Dir)
		return ExitProblems
	}
	if len(r.Changes) == 0 {
		fmt.Fprintln(out, "exposed items: no change")
	} else {
		fmt.Fprintln(out, "exposed items:")
		for _, c := range r.Changes {
			id := ""
			if c.Item.ID != "" {
				id = " (" + c.Item.ID + ")"
			}
			fmt.Fprintf(out, "  %-7s %s%s\n", c.What, c.Item, id)
		}
	}
	proposed := r.Proposed
	if proposed == "" {
		proposed = "none, nothing in the graph changed"
	}
	fmt.Fprintf(out, "proposed: %s\n", proposed)
	if r.Uncommitted {
		fmt.Fprintln(out, "the graph has changes that are not committed, and they are not counted")
	}
	return ExitOK
}

// reportBroken names the project folders that cannot be read.
func reportBroken(errw io.Writer, problems []project.Problem) {
	for _, p := range problems {
		fmt.Fprintf(errw, "forma: cannot read the project in %s: %v\n", p.Dir, p.Err)
	}
}

// warnBroken reports, after a change, the projects that could not be checked
// for the repository.
func warnBroken(h project.Home, errw io.Writer) {
	_, problems, err := h.List()
	if err != nil {
		fmt.Fprintln(errw, "forma:", err)
		return
	}
	if len(problems) > 0 {
		reportBroken(errw, problems)
		fmt.Fprintln(errw, "forma: a project that cannot be read may hold this repository too")
	}
}

func runProjectList(args []string, out, errw io.Writer) int {
	set := newFlags("project list", "", errw)
	asJSON := set.Bool("json", false, "print the projects as JSON")
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		set.Usage()
		return ExitUsage
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	projects, problems, err := h.List()
	if err != nil {
		return fail(errw, err)
	}
	reportBroken(errw, problems)
	code = ExitOK
	if len(problems) > 0 {
		code = ExitProblems
	}
	if *asJSON {
		b, err := store.EncodeJSON(projects)
		if err != nil {
			return fail(errw, err)
		}
		out.Write(b)
		return code
	}
	if len(projects) == 0 {
		fmt.Fprintf(out, "no projects to list in %s\n", h.Dir)
	}
	for _, p := range projects {
		fmt.Fprintf(out, "%s  %s\n  folder: %s\n", p.Name, p.ID, p.Dir)
		for _, r := range p.Repositories {
			path := r.Path
			if path == "" {
				path = "not on this machine"
				if r.Remote != "" {
					path += " (" + r.Remote + ")"
				}
			}
			fmt.Fprintf(out, "  repository %s: %s\n", r.Name, path)
		}
	}
	return code
}

func runProjectOpen(args []string, out, errw io.Writer) int {
	set := newFlags("project open", "<project>", errw)
	v := addViewerFlags(set)
	screenHelp(set, errw)
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		set.Usage()
		return ExitUsage
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	p, err := h.Get(pos[0])
	if err != nil {
		return fail(errw, err)
	}
	return v.open(h, p, out, errw)
}

// runHere is forma . : it opens the project of the current directory, and
// asks what to do with a repository that no project claims.
func runHere(args []string, out, errw io.Writer) int {
	set := newFlags(".", "", errw)
	v := addViewerFlags(set)
	screenHelp(set, errw)
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		set.Usage()
		return ExitUsage
	}
	// Refuse what cannot be opened before anything is made or recorded.
	if err := v.checkFlags(); err != nil {
		return fail(errw, err)
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	sayInside(errw)
	p, claimed, err := h.Find(".")
	if err != nil {
		return refuse(errw, err)
	}
	if !claimed {
		if p, code = askHere(h, out, errw); code != ExitOK {
			return code
		}
	}
	return v.open(h, p, out, errw)
}

// shownInside is how many of the repositories inside one are named.
const shownInside = 5

// sayInside notes, at the top of a repository that holds others, that what is
// opened is its own project: the others are not part of it.
func sayInside(errw io.Writer) {
	dir, err := os.Getwd()
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil || !project.AtTop(dir) {
		return
	}
	found, err := folder.Find(context.Background(), dir)
	n := len(found.Repositories)
	if err != nil || n == 0 {
		return
	}
	var names []string
	for _, name := range found.Repositories[:min(n, shownInside)] {
		names = append(names, strconv.Quote(name))
	}
	more := ""
	if n > shownInside {
		more = fmt.Sprintf(" and %d more", n-shownInside)
	}
	fmt.Fprintf(errw, "forma: this folder is a repository that holds others (%s%s): this opens its own project, and they are not looked at. "+
		"To make projects of them, run forma project onboard on a folder of repositories that is in no repository\n",
		strings.Join(names, ", "), more)
}

// askHere puts the one question about a repository that no project claims, and
// does what the answer says.
func askHere(h project.Home, out, errw io.Writer) (project.Project, int) {
	var none project.Project
	if !isTerminal() {
		fmt.Fprintln(errw, "forma: no project claims this repository, and standard input is not a terminal to ask on. Run one of:")
		fmt.Fprintln(errw, "  forma project new")
		fmt.Fprintln(errw, "  forma project add <project>")
		return none, ExitProblems
	}
	projects, problems, err := h.List()
	if err != nil {
		return none, fail(errw, err)
	}
	reportBroken(errw, problems)
	fmt.Fprintln(out, "No project claims this repository.")
	fmt.Fprintln(out, "  n  start a new project")
	for i, p := range projects {
		fmt.Fprintf(out, "  %d  add it to %s (%s)\n", i+1, p.Name, p.ID)
	}
	fmt.Fprint(out, "Your choice (empty does nothing): ")
	line, err := bufio.NewReader(stdin).ReadString('\n')
	answer := strings.TrimSpace(line)
	if errors.Is(err, io.EOF) {
		fmt.Fprintln(out)
		answer = ""
	} else if err != nil {
		return none, fail(errw, fmt.Errorf("read the answer: %w", err))
	}
	if answer == "n" {
		return newProject(h, ".", "", "", out, errw)
	}
	if i, err := strconv.Atoi(answer); err == nil && i >= 1 && i <= len(projects) {
		return addRepository(h, projects[i-1].ID, ".", "", out, errw)
	}
	fmt.Fprintln(errw, "forma: nothing was done")
	return none, ExitProblems
}
