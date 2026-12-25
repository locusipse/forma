package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// forma explorer, and the screen of forma . and forma project open, serve a
// graph in the foreground and open it in the browser. Tests replace these.
var (
	viewerIdle  = 5 * time.Minute
	viewerPort  = servePort // used without --port; a free port when it is taken
	openBrowser = browserOpen
)

// browserWait is how long the program that opens the browser is given to fail.
var browserWait = 3 * time.Second

type viewerFlags struct {
	set    *flag.FlagSet
	noOpen *bool
	port   *int
	page   *string
}

func addViewerFlags(set *flag.FlagSet) viewerFlags {
	return viewerFlags{
		set:    set,
		noOpen: set.Bool("no-open", false, "print the address and do not open the browser"),
		port:   set.Int("port", servePort, "the port to listen on; 0 lets the system pick one; without the flag, a free port is used when the usual one is taken"),
		page:   set.String("page", "", "override the packaged viewer with a built page folder"),
	}
}

func (v viewerFlags) portGiven() bool {
	given := false
	v.set.Visit(func(f *flag.Flag) { given = given || f.Name == "port" })
	return given
}

// check refuses, before a command changes anything, what could not serve.
func (v viewerFlags) check() error {
	if err := v.checkFlags(); err != nil {
		return err
	}
	if *v.page == "" && packagedExplorer == nil {
		return errors.New("this build has no packaged viewer: build one with make build-explorer, or give a built page folder with --page <folder>")
	}
	return nil
}

// checkFlags refuses flags that are wrong whatever the build.
func (v viewerFlags) checkFlags() error {
	if *v.port < 0 || *v.port > 65535 {
		return fmt.Errorf("--port %d is not a port (0 to 65535)", *v.port)
	}
	if *v.page == "" {
		return nil
	}
	if info, err := os.Stat(*v.page); err != nil || !info.IsDir() {
		return fmt.Errorf("--page %s is not a folder", *v.page)
	}
	return nil
}

func (v viewerFlags) listen() (net.Listener, error) {
	address := func(port int) string { return net.JoinHostPort(serveHost, strconv.Itoa(port)) }
	if v.portGiven() {
		return net.Listen("tcp", address(*v.port))
	}
	ln, err := net.Listen("tcp", address(viewerPort))
	if errors.Is(err, syscall.EADDRINUSE) {
		return net.Listen("tcp", address(0))
	}
	return ln, err
}

// serve serves the graph of the folder named until it is idle or stopped, or
// parent ends, and opens the browser once the server is listening.
func (v viewerFlags) serve(parent context.Context, folder string, out, errw io.Writer) int {
	if err := v.check(); err != nil {
		return fail(errw, err)
	}
	p, err := openGraphProject(folder)
	if err != nil {
		return fail(errw, err)
	}
	errw = &lockedWriter{w: errw}
	srv, err := newServer(p, *v.page, errw)
	if err != nil {
		return fail(errw, err)
	}
	if *v.page == "" {
		srv.viewer = packagedExplorer
	}
	ln, err := v.listen()
	if err != nil {
		return fail(errw, err)
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	var opening sync.WaitGroup
	defer opening.Wait()
	if !*v.noOpen {
		url := fmt.Sprintf("http://%s/", ln.Addr())
		opening.Add(1)
		go func() {
			defer opening.Done()
			if err := openBrowser(url); err != nil {
				fmt.Fprintf(errw, "forma: could not open the browser (%v); open %s yourself\n", err, url)
			}
		}()
	}
	return serveOn(ctx, ln, srv, out, errw, viewerIdle)
}

// browserOpen asks the system to open a URL. A program that is still running
// after browserWait is taken to have opened it.
func browserOpen(url string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, url)
	// Ctrl-C stops the server, not a browser this started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	case <-time.After(browserWait):
		return nil
	}
}

// A lockedWriter lets the server and the browser's opening write to one stream.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

// runExplorer opens the graph of a folder in the viewer.
func runExplorer(args []string, out, errw io.Writer) int {
	set := newFlags("explorer", "[dir]", errw)
	v := addViewerFlags(set)
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		set.Usage()
		return ExitUsage
	}
	folder := "."
	if len(pos) == 1 {
		folder = pos[0]
	}
	return v.serve(context.Background(), folder, out, errw)
}
