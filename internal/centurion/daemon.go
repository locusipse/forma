package centurion

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	startWait = 10 * time.Second
	idleExit  = "5m"
)

// The operations of the daemon that Forma uses.
var needed = []string{"run.start_bundle", "run.list", "run.follow", "run.cancel", "bundle.list", "daemon.hold",
	"centurion.run.get", "centurion.gate.answer"}

// A DaemonError says why no daemon could be reached.
type DaemonError struct{ Why string }

func (e *DaemonError) Error() string { return "Centurion's daemon did not start: " + e.Why }

// Connect connects to the daemon of the database, and starts one, detached and
// retiring when idle, when none answers. A daemon that lacks an operation is
// ErrOldDaemon.
func (c *Centurion) Connect(ctx context.Context) (*Conn, error) {
	socket := c.Database + ".sock"
	conn, err := dial(ctx, socket, c.Client)
	if err != nil {
		conn, err = c.start(ctx, socket)
	}
	if err != nil {
		return nil, err
	}
	return usable(conn)
}

// Join connects to the daemon of the database only when one already answers.
func (c *Centurion) Join(ctx context.Context) (*Conn, error) {
	conn, err := dial(ctx, c.Database+".sock", c.Client)
	if err != nil {
		return nil, err
	}
	return usable(conn)
}

func usable(conn *Conn) (*Conn, error) {
	for _, op := range needed {
		if !slices.Contains(conn.Ops, op) {
			conn.Close()
			return nil, ErrOldDaemon
		}
	}
	return conn, nil
}

// daemonProgram is the centuriond beside the centurion command, else the one on
// the PATH.
func (c *Centurion) daemonProgram() (string, error) {
	program := c.Program
	if resolved, err := filepath.EvalSymlinks(program); err == nil {
		program = resolved
	}
	for _, p := range []string{filepath.Join(filepath.Dir(c.Program), "centuriond"), filepath.Join(filepath.Dir(program), "centuriond"), "centuriond"} {
		if found, err := exec.LookPath(p); err == nil {
			return found, nil
		}
	}
	return "", &DaemonError{"there is no centuriond beside " + c.Program}
}

func (c *Centurion) start(ctx context.Context, socket string) (*Conn, error) {
	program, err := c.daemonProgram()
	if err != nil {
		return nil, err
	}
	logPath := c.Database + ".serve.log"
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return nil, &DaemonError{err.Error()}
	}
	log, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return nil, &DaemonError{err.Error()}
	}
	defer log.Close()
	cmd := exec.Command(program, "--database", c.Database, "serve", "--idle-exit", idleExit)
	cmd.Stdout, cmd.Stderr = log, log // and no standard input: /dev/null
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = "/"
	if err := cmd.Start(); err != nil {
		return nil, &DaemonError{err.Error()}
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait() // reap it, should it end while this command runs
		close(exited)
	}()
	deadline := time.Now().Add(startWait)
	for {
		conn, err := dial(ctx, socket, c.Client)
		if err == nil {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
		select {
		case <-exited:
			// It may have lost to a daemon that started beside it: give that one a moment.
			if until := time.Now().Add(2 * time.Second); until.Before(deadline) {
				deadline = until
			}
			exited = nil
		default:
		}
		if time.Now().After(deadline) {
			why := err.Error()
			if errors.Is(err, syscall.EINVAL) && len(socket) > 100 {
				why = "the socket path is too long: " + socket
			}
			return nil, &DaemonError{fmt.Sprintf("%s; see %s", strings.TrimSpace(why), logPath)}
		}
	}
}
