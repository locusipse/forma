package settings

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func aChange(t *testing.T, home string) Change {
	t.Helper()
	c, err := Prepare(home, Depth, "parts")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Two sets at once are both kept.
func TestTwoSetsAtOnceAreBothKept(t *testing.T) {
	for range 30 {
		home := t.TempDir()
		var wait sync.WaitGroup
		for _, c := range []Change{aChange(t, home), func() Change {
			c, err := Prepare(home, MaxRead, "9000")
			if err != nil {
				t.Fatal(err)
			}
			return c
		}()} {
			wait.Add(1)
			go func() {
				defer wait.Done()
				if _, err := c.Write(); err != nil {
					t.Error(err)
				}
			}()
		}
		wait.Wait()
		if data, _ := os.ReadFile(filepath.Join(home, FileName)); !strings.Contains(string(data), "parts") || !strings.Contains(string(data), "9000") {
			t.Fatalf("one was lost: %q", data)
		}
	}
}

// held locks the folder as a write does, until the returned function is called.
func held(t *testing.T, dir string) func() {
	t.Helper()
	d, err := os.Open(dir)
	if err == nil {
		err = syscall.Flock(int(d.Fd()), syscall.LOCK_EX)
	}
	if err != nil {
		t.Fatal(err)
	}
	return func() { d.Close() }
}

// A write waits for another that holds the folder, and reads the file only then.
func TestAWriteReadsAndRenamesUnderTheLock(t *testing.T) {
	home := t.TempDir()
	change := aChange(t, home)
	release := held(t, home)
	done := make(chan error, 1)
	go func() {
		_, err := change.Write()
		done <- err
	}()
	select {
	case err := <-done:
		release()
		t.Fatalf("it did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	file := filepath.Join(home, FileName)
	if err := os.WriteFile(file, []byte("other = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); !strings.HasPrefix(string(data), "other = 1\n") || len(data) == len("other = 1\n") {
		t.Errorf("file %q", data)
	}
}

func TestALinkThatLeadsNowhereStays(t *testing.T) {
	home := t.TempDir()
	change := aChange(t, home)
	file := filepath.Join(home, FileName)
	nowhere := filepath.Join(home, "gone", "config.toml")
	if err := os.Symlink(nowhere, file); err != nil {
		t.Fatal(err)
	}
	if _, err := change.Write(); err == nil {
		t.Error("written")
	}
	if to, err := os.Readlink(file); err != nil || to != nowhere {
		t.Errorf("the link is gone: %q %v", to, err)
	}
}
