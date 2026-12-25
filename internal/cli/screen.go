package cli

// The terminal screen of a project, which forma . and forma project open show,
// and the plain overview they print without a terminal. The screen accepts,
// rejects and edits nothing: it opens the web viewer and hands the terminal to
// forma extract and forma build, with their own approvals.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/extract"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
)

// The views of the screen.
const (
	viewThread = "thread"
	viewQueue  = "queue"
	viewStale  = "stale"
)

// errorItem stands in a view for what cannot be read; its detail says why.
const errorItem = "!error"

// The most lines of a part of the plain overview.
const maxOverview = 10

// screenHelp adds to a command's help what it shows and how it exits.
func screenHelp(set *flag.FlagSet, errw io.Writer) {
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nShows the project on a terminal screen: its thread view, its decision queue and what is stale.")
		fmt.Fprintln(errw, "The flags are for the screen's web viewer action. Without a terminal it prints what waits")
		fmt.Fprintln(errw, "and what is stale, and serves nothing. Exit codes: 0 shown, 1 a part cannot be read, 2 usage")
		fmt.Fprintln(errw, "or I/O error.")
	}
}

// open shows a project: the screen on a terminal, else the plain overview.
func (v viewerFlags) open(h project.Home, p project.Project, out, errw io.Writer) int {
	if !onTerminal(out) {
		return overview(h, p, out, errw)
	}
	// Ctrl-C is the screen's to take: here it would end the screen while the
	// viewer or a run has the terminal.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	source := &screenSource{home: h, id: p.ID, viewer: v}
	err := etui.Browse(ctx, source, etui.BrowseOptions{Title: "forma: " + p.Name, In: stdin, Out: out})
	if errors.Is(err, etui.ErrNoTerminal) {
		return overview(h, p, out, errw)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		return fail(errw, err)
	}
	return ExitOK
}

// A screenSource gives the screen the facts of one project. The screen asks
// for the index when it opens and at every refresh, which drops what was read.
type screenSource struct {
	home   project.Home
	id     string
	viewer viewerFlags

	mu   sync.Mutex
	read *facts
}

func (s *screenSource) facts() *facts {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read == nil {
		s.read = newFacts(s.home, s.id)
	}
	return s.read
}

func (s *screenSource) Index(context.Context) (etui.Index, error) {
	s.mu.Lock()
	s.read = nil
	s.mu.Unlock()
	f := s.facts()
	ix := etui.Index{Views: []etui.View{{ID: viewThread, Title: "Thread"}, {ID: viewQueue, Title: "Decisions"}, {ID: viewStale, Title: "Stale"}}}
	if f.err == nil {
		ix.Actions = []etui.Action{s.viewerAction(f.project), runAction("e", extractCommand, runExtract, f.project,
			"It starts an extract of "+f.project.Name+" in Centurion, or joins the one that is active. A model is called, for at most 10 USD, and each step stops for your approval."),
			runAction("b", buildCommand, runBuild, f.project,
				"It starts a build of "+f.project.Name+" in Centurion, or joins the one that is active. You approve before it builds. Its model turns cost at most 10 USD.")}
	}
	return ix, nil
}

// cannot is an action that cannot work now and says why.
func cannot(key, label string, why error) etui.Action {
	return etui.Action{Key: key, Label: label, Run: func(context.Context) (string, error) { return "", why }}
}

// viewerAction serves the graph to the web viewer until it is stopped or idle.
func (s *screenSource) viewerAction(p project.Project) etui.Action {
	const key, label = "o", "web viewer"
	if err := s.viewer.check(); err != nil {
		return cannot(key, label, err)
	}
	return etui.Action{Key: key, Label: label, Handover: func(ctx context.Context, in, out *os.File) error {
		fmt.Fprintln(out, "Serving the web viewer. Ctrl-C returns to the screen.")
		return handover(ctx, in, out, func(errw io.Writer) int { return s.viewer.serve(ctx, p.Dir, out, errw) })
	}}
}

// runAction hands the terminal to forma extract or forma build.
func runAction(key string, r runCommand, run func([]string, io.Writer, io.Writer) int, p project.Project, confirm string) etui.Action {
	if _, err := centurion.Find("forma/" + Version); errors.Is(err, centurion.ErrNotInstalled) {
		return cannot(key, r.word, errors.New(r.needsCenturion()))
	}
	return etui.Action{Key: key, Label: r.word, Confirm: confirm, Handover: func(ctx context.Context, in, out *os.File) error {
		return handover(ctx, in, out, func(errw io.Writer) int { return run([]string{p.ID}, out, errw) })
	}}
}

// handover runs a command on the terminal and waits for Enter, so that what it
// printed can be read. A command that failed gives its last message.
func handover(ctx context.Context, in, out *os.File, run func(errw io.Writer) int) error {
	var said bytes.Buffer
	code := run(io.MultiWriter(out, &said))
	fmt.Fprint(out, "\nPress Enter to return to the screen. ")
	entered := make(chan struct{})
	go func() {
		defer close(entered)
		_, _ = bufio.NewReader(in).ReadString('\n') // an end of input returns too
	}()
	select {
	case <-entered:
	case <-ctx.Done():
	}
	if code == ExitOK || code == ExitWaiting {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(said.String()), "\n")
	if last := strings.TrimPrefix(lines[len(lines)-1], "forma: "); last != "" {
		return errors.New(last)
	}
	return fmt.Errorf("it ended with exit code %d", code)
}

func (s *screenSource) Items(_ context.Context, view, parent string) ([]etui.Item, error) {
	f := s.facts()
	switch view {
	case viewThread:
		l, err := f.graph()
		if err != nil {
			return errorItems(err), nil
		}
		var out []etui.Item
		for _, r := range l.children[parent] {
			out = append(out, nodeItem(r, len(l.children[r.ID]) > 0))
		}
		return out, nil
	case viewQueue:
		queue, err := f.queue()
		if err != nil {
			return errorItems(err), nil
		}
		var out []etui.Item
		for _, q := range queue {
			title := q.Name
			if q.Intent != "" {
				title += ": " + q.Intent
			}
			out = append(out, etui.Item{ID: q.ID, Title: title, Status: q.Kind, Tone: etui.Attention})
		}
		return out, nil
	case viewStale:
		var out []etui.Item
		for _, sec := range f.sections() {
			if parent == "" {
				out = append(out, sec.item())
			} else if sec.id == parent {
				for _, e := range sec.entries {
					out = append(out, etui.Item{ID: sec.id + "/" + e.id, Title: e.title, Status: e.status, Tone: e.tone})
				}
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("there is no view %q", view)
}

func errorItems(err error) []etui.Item {
	// The first line of the error, or for a graph with errors the count of
	// them; the detail has it whole.
	first, _, _ := strings.Cut(err.Error(), "\n")
	return []etui.Item{{ID: errorItem, Title: first, Status: "error", Tone: etui.Bad}}
}

func nodeItem(r store.NodeRow, branch bool) etui.Item {
	item := etui.Item{ID: r.ID, Title: r.Name + " (" + r.Kind + ")", Status: r.Status, Branch: branch}
	if r.Status == arch.StatusOpen {
		item.Tone = etui.Attention
	}
	return item
}

func (sec *section) item() etui.Item {
	item := etui.Item{ID: sec.id, Title: fmt.Sprintf("%s (%d)", sec.title, len(sec.entries)), Status: "none", Tone: etui.Good,
		Branch: len(sec.entries) > 0}
	switch {
	case sec.err != nil:
		item.Title, item.Status, item.Tone = sec.title, "cannot tell", etui.Bad
	case len(sec.entries) > 0:
		item.Status, item.Tone = "", etui.Neutral
		for _, e := range sec.entries {
			item.Tone = max(item.Tone, e.tone)
		}
	}
	return item
}

func (s *screenSource) Detail(_ context.Context, view, id string) (string, error) {
	f := s.facts()
	if view == viewStale {
		key, rest, isEntry := strings.Cut(id, "/")
		for _, sec := range f.sections() {
			if sec.id != key {
				continue
			}
			if !isEntry {
				if sec.err != nil {
					return sec.about + "\n\n" + errorText(sec.err), nil
				}
				return sec.about, nil
			}
			for _, e := range sec.entries {
				if e.id == rest {
					return e.detail, nil
				}
			}
		}
		return "", errors.New("it is no longer listed: press r")
	}
	if id == errorItem {
		_, err := f.graph()
		if err == nil {
			_, err = f.queue()
		}
		if err == nil {
			return "", nil
		}
		return errorText(err), nil
	}
	if view == viewQueue {
		return f.recordDetail(id)
	}
	return f.nodeDetail(id)
}

// overview prints what waits on the person and what is stale, in a few plain
// lines. It returns ExitProblems when a part cannot be read, else ExitOK.
func overview(h project.Home, p project.Project, out, errw io.Writer) int {
	f := newFacts(h, p.ID)
	if f.err != nil {
		return fail(errw, f.err)
	}
	code := ExitOK
	// Names and messages are anyone's text: each line is printed as one.
	say := func(format string, args ...any) {
		s := strings.Map(func(r rune) rune {
			if extract.Unseen(r) {
				return ' '
			}
			return r
		}, fmt.Sprintf(format, args...))
		fmt.Fprintln(out, strings.TrimRight(s, " "))
	}
	list := func(title string, lines []string) {
		say("%s (%d):", title, len(lines))
		for i, l := range lines {
			if i == maxOverview {
				say("  and %d more", len(lines)-i)
				break
			}
			say("  %s", l)
		}
	}
	say("Project %s", p.Name)
	listed := false
	queue, err := f.queue()
	_, graphErr := f.graph()
	switch {
	case graphErr != nil:
		code, listed = ExitProblems, true
		lines := strings.Split(errorText(graphErr), "\n")
		// The last two lines of a graph with errors count them and say what follows.
		if n := len(lines) - 2; n > maxOverview {
			more := fmt.Sprintf("and %d more: forma lint %s lists them", n-maxOverview, p.Dir)
			lines = append(append(lines[:maxOverview:maxOverview], more), lines[n:]...)
		}
		for _, line := range lines {
			say("%s", line)
		}
	case err != nil:
		code, listed = ExitProblems, true
		say("Waiting on you: cannot tell: %v", err)
	case len(queue) > 0:
		listed = true
		var lines []string
		for _, q := range queue {
			line := q.Kind + " " + q.Name
			if q.Intent != "" {
				line += ": " + q.Intent
			}
			lines = append(lines, line)
		}
		list("Waiting on you", lines)
	}
	for _, sec := range f.sections() {
		if sec.err != nil {
			code, listed = ExitProblems, true
			// The graph's own error is said once.
			if graphErr == nil {
				say("%s: cannot tell: %v", sec.title, sec.err)
			}
			continue
		}
		var lines []string
		for _, e := range sec.entries {
			if e.unknown {
				code = ExitProblems
			}
			lines = append(lines, e.title+": "+e.status)
		}
		if len(lines) > 0 {
			listed = true
			list(sec.title, lines)
		}
	}
	if !listed {
		say("Nothing waits on you and nothing is stale.")
	}
	say("On a terminal, forma project open %s shows the screen.", p.Name)
	return code
}
