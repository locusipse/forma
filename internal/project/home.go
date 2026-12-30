// Package project keeps the projects of Forma's home: a folder per project
// with its manifest and graph, and the file that says where this machine has
// each repository a project names.
//
// Nothing here writes to a code repository.
package project

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"syscall"
	"testing"
)

// HomeVariable names the environment variable that moves Forma's home.
const HomeVariable = "FORMA_HOME"

// Names in the home and in a project folder.
const (
	projectsDir      = "projects"
	ManifestFile     = "project.json"
	GraphDir         = "graph"
	repositoriesFile = "repositories.json"
	lockFile         = ".lock"
	planarFile       = "planar.json"
	pendingFile      = "planar-pending.json"
)

// A Home is Forma's home folder. It need not exist yet.
type Home struct {
	Dir    string
	planar *planar // nil without Planar
}

// DefaultHome is the home named by FORMA_HOME, or ~/.forma when it is not set.
func DefaultHome() (Home, error) {
	h, err := defaultHome()
	if err == nil && testing.Testing() {
		refuseThePersonsHome(h)
	}
	return h, err
}

// refuseThePersonsHome panics where a test asks for the home of the account it
// runs as: a command there changes what is in it.
func refuseThePersonsHome(h Home) {
	account, err := user.Current()
	if err == nil && h.Dir == filepath.Join(account.HomeDir, ".forma") {
		panic("a test opened " + h.Dir + ": give it a home of its own")
	}
}

func defaultHome() (Home, error) {
	if dir := os.Getenv(HomeVariable); dir != "" {
		if !filepath.IsAbs(dir) {
			return Home{}, fmt.Errorf("%s must be an absolute path, not %q", HomeVariable, dir)
		}
		return Home{Dir: filepath.Clean(dir)}, nil
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return Home{}, fmt.Errorf("find the home folder (set %s): %w", HomeVariable, err)
	}
	if !filepath.IsAbs(user) {
		return Home{}, fmt.Errorf("the home folder %q is not an absolute path: set %s", user, HomeVariable)
	}
	return Home{Dir: filepath.Join(user, ".forma")}, nil
}

func (h Home) projects() string     { return filepath.Join(h.Dir, projectsDir) }
func (h Home) repositories() string { return filepath.Join(h.Dir, repositoriesFile) }
func (h Home) planarFile() string   { return filepath.Join(h.Dir, planarFile) }
func (h Home) pendingFile() string  { return filepath.Join(h.Dir, pendingFile) }

// lock takes the home's lock and returns the function that releases it. Hold
// it from the first read to the last write of a change.
func (h Home) lock() (func(), error) {
	if err := os.MkdirAll(h.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create %s: %w", h.Dir, err)
	}
	f, err := os.OpenFile(filepath.Join(h.Dir, lockFile), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", h.Dir, err)
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("lock %s: %w", h.Dir, err)
	}
	return func() { f.Close() }, nil // closing releases the lock
}

// tryLock is lock without waiting: free is false when another process holds it.
func (h Home) tryLock() (unlock func(), free bool, err error) {
	if err := os.MkdirAll(h.Dir, 0o755); err != nil {
		return nil, false, fmt.Errorf("create %s: %w", h.Dir, err)
	}
	f, err := os.OpenFile(filepath.Join(h.Dir, lockFile), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, fmt.Errorf("lock %s: %w", h.Dir, err)
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("lock %s: %w", h.Dir, err)
	}
	return func() { f.Close() }, true, nil
}
