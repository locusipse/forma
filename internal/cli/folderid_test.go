package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/project"
)

// statOf is a file's information with another stat behind it.
type statOf struct {
	fs.FileInfo
	stat *syscall.Stat_t
}

func (s statOf) Sys() any { return s.stat }

// A volume's device number changes when the machine restarts or the volume is
// mounted again, and the folder is the same.
func TestAFolderIsTheSameOnAnotherDevice(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	was := *info.Sys().(*syscall.Stat_t)
	moved, other := was, was
	moved.Dev++
	other.Ino++
	id := identityOf(statOf{info, &was})
	if id == "" || identityOf(statOf{info, &moved}) != id {
		t.Errorf("another device: %q, and %q", id, identityOf(statOf{info, &moved}))
	}
	if identityOf(statOf{info, &other}) == id {
		t.Errorf("another inode is the same folder: %q", id)
	}
}

// A step waits for another command of the folder, and looks at the folder when
// its turn has come.
func TestAStepLooksAtTheFolderAfterItsWait(t *testing.T) {
	h := project.Home{Dir: t.TempDir()}
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := onboardLock(h, dir, "lock", true)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	input := struct {
		Folder   string `json:"folder"`
		FolderID string `json:"folder_id"`
	}{dir, folderID(dir)}
	go func() {
		_, err := onboardRead(h, input)
		done <- err
	}()
	time.Sleep(500 * time.Millisecond)
	if err := os.Rename(dir, dir+"-before"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	unlock()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "is not the one this run was started for") {
		t.Errorf("read the folder put in its place: %v", err)
	}
}
