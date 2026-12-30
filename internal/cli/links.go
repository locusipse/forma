package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
)

func linkUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: forma link add [--pin] [--project P] <node> <other project> <item>")
	fmt.Fprintln(w, "       forma link list [--project P] [--json]")
	fmt.Fprintln(w, "       forma link check [--project P] [--json]")
	fmt.Fprintln(w, "       forma link move [--project P] <node> <item>")
	fmt.Fprintln(w, "       forma link replace [--project P] [--try] [--at <commit>] <node> <other project> <old item> [<new item>...]")
}

// runLink adds, lists, checks and moves the links of a project to items that
// other projects expose.
func runLink(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		linkUsage(errw)
		return ExitUsage
	}
	switch args[0] {
	case "add":
		return runLinkAdd(args[1:], out, errw)
	case "list":
		return runLinkReport("link list", args[1:], out, errw, project.Home.Links)
	case "check":
		return runLinkReport("link check", args[1:], out, errw, project.Home.CheckLinks)
	case "move":
		return runLinkMove(args[1:], out, errw)
	case "replace":
		return runLinkReplace(args[1:], out, errw)
	case "-h", "--help", "help":
		linkUsage(out)
		return ExitOK
	}
	fmt.Fprintf(errw, "forma: unknown link command %q\n\n", args[0])
	linkUsage(errw)
	return ExitUsage
}

func projectFlag(set *flag.FlagSet) *string {
	return set.String("project", "", "the `project` that holds the links, by ID or name (default: that of the current directory)")
}

// linkProject is the home and the project a link command works on: the named
// one, or else that of the current directory.
func linkProject(ref string, errw io.Writer) (project.Home, string, int) {
	h, err := openHome(errw)
	if err != nil {
		return h, "", fail(errw, err)
	}
	if ref != "" {
		return h, ref, ExitOK
	}
	p, claimed, err := h.Find(".")
	switch {
	case errors.Is(err, project.ErrNoRepository):
	case err != nil:
		return h, "", refuse(errw, err)
	case claimed:
		return h, p.ID, ExitOK
	}
	fmt.Fprintln(errw, "forma: no project claims this directory: name one with --project")
	return h, "", ExitProblems
}

func runLinkAdd(args []string, out, errw io.Writer) int {
	set := newFlags("link add", "<node> <other project> <item>", errw)
	named := projectFlag(set)
	pin := set.Bool("pin", false, "keep the record until forma link move; by default it follows the item")
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) != 3 {
		set.Usage()
		return ExitUsage
	}
	h, ref, code := linkProject(*named, errw)
	if code != ExitOK {
		return code
	}
	l, err := h.AddLink(ref, pos[0], pos[1], pos[2], *pin)
	if err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "linked %s to %s of project %s (%s)\n", l.NodeName, strings.Join(l.ItemNames, ", "), l.OtherName, l.Follow)
	if l.Uncommitted {
		fmt.Fprintf(out, "project %s has changes that are not committed, and they are not read\n", l.OtherName)
	}
	if l.NodeKind == "system" {
		fmt.Fprintf(out, "%s is a system, which is not a unit: a moved record makes nothing stale\n", l.NodeName)
	}
	return ExitOK
}

// runLinkReport is link list and link check: read gives the report.
func runLinkReport(name string, args []string, out, errw io.Writer, read func(project.Home, string) (project.LinkReport, error)) int {
	set := newFlags(name, "", errw)
	named := projectFlag(set)
	asJSON := set.Bool("json", false, "print the links as JSON")
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		set.Usage()
		return ExitUsage
	}
	h, ref, code := linkProject(*named, errw)
	if code != ExitOK {
		return code
	}
	r, err := read(h, ref)
	if err != nil {
		return fail(errw, err)
	}
	if *asJSON {
		b, err := store.EncodeJSON(r)
		if err != nil {
			return fail(errw, err)
		}
		out.Write(b)
	} else {
		writeLinks(out, r)
	}
	// Said on the error stream, so that --json stays one object.
	var refused []string
	for _, l := range r.Links {
		if l.Refused != "" && !slices.Contains(refused, l.Refused) {
			refused = append(refused, l.Refused)
			fmt.Fprintln(errw, "forma: a record was not moved:", l.Refused)
		}
	}
	writeUncommitted(errw, r)
	// list only reports; check fails for a broken link.
	if name != "link check" {
		return ExitOK
	}
	if r.Broken() {
		fmt.Fprintln(errw, "forma: a link is broken")
	}
	if r.Broken() || r.Refused() {
		return ExitProblems
	}
	return ExitOK
}

func runLinkMove(args []string, out, errw io.Writer) int {
	set := newFlags("link move", "<node> <item>", errw)
	named := projectFlag(set)
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) != 2 {
		set.Usage()
		return ExitUsage
	}
	h, ref, code := linkProject(*named, errw)
	if code != ExitOK {
		return code
	}
	r, err := h.MoveLink(ref, pos[0], pos[1])
	if err != nil {
		return fail(errw, err)
	}
	writeUncommitted(errw, r)
	if r.Commit == "" {
		fmt.Fprintln(out, "the record is at the latest commit: nothing changed")
		return ExitOK
	}
	writeLinks(out, r)
	return ExitOK
}

func writeUncommitted(errw io.Writer, r project.LinkReport) {
	for _, file := range r.Uncommitted {
		fmt.Fprintf(errw, "forma: %s holds a link and has changes that are not committed\n", file)
	}
}

func writeLinks(out io.Writer, r project.LinkReport) {
	if len(r.Links) == 0 {
		fmt.Fprintln(out, "no links")
	}
	for _, l := range r.Links {
		name, item := l.OtherName, strings.Join(l.ItemNames, ", ")
		if name == "" {
			name = l.OtherProject
		}
		if item == "" {
			item = l.Item
		}
		fmt.Fprintf(out, "%s -> %s of %s  %s  %s\n", l.NodeName, item, name, l.Follow, l.State)
		fmt.Fprintf(out, "  item %s of %s\n", l.Item, l.OtherProject)
		fmt.Fprintf(out, "  checked at %s", record(l.Checked.Version, l.Checked.Commit))
		if l.Was != nil {
			fmt.Fprintf(out, ", was %s", record(l.Was.Version, l.Was.Commit))
		}
		fmt.Fprintln(out)
		if n := l.VersionsBehind; n != nil && *n > 0 {
			fmt.Fprintf(out, "  %s\n", behindWords(l))
		}
		if l.Problem != "" {
			fmt.Fprintf(out, "  %s\n", l.Problem)
		}
		if l.Uncommitted {
			fmt.Fprintf(out, "  %s has changes that are not committed, and they are not read\n", name)
		}
	}
}

// behindWords says how far behind a link is, and which of those versions
// change its item. The link has versions behind.
func behindWords(l project.LinkStatus) string {
	var changing []string
	for _, v := range l.Versions {
		switch {
		case v.ChangesItem == nil:
			changing = append(changing, v.Version+" (unknown)")
		case *v.ChangesItem:
			changing = append(changing, v.Version)
		}
	}
	if len(changing) == 0 {
		changing = []string{"none"}
	}
	noun := "versions"
	if *l.VersionsBehind == 1 {
		noun = "version"
	}
	return fmt.Sprintf("%d %s behind; changing the item: %s", *l.VersionsBehind, noun, strings.Join(changing, ", "))
}

// record is a link's record in words.
func record(version, commit string) string {
	short := commit[:min(12, len(commit))]
	if version == "" {
		return "commit " + short
	}
	return "version " + version + ", commit " + short
}
