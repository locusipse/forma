package project

// A change of several files of a project folder is made whole or not at all,
// though the process that makes it may be killed at any point. The old and the
// new content of every file is written down first. A later command that finds
// that record puts the old content back, unless the commit was made. It never
// stashes, resets or removes anything else, and it does nothing where a file
// holds something that is neither: that is a person's work.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/atomicfile"
)

// A FileChange is one file of a project folder, by its path there with slashes,
// before and after a change. nil is a file that is not there.
type FileChange struct {
	Path   string `json:"path"`
	Before []byte `json:"before"`
	After  []byte `json:"after"`
}

type journal struct {
	Message string       `json:"message"`
	Files   []FileChange `json:"files"`
}

// journalPath is in the folder of what Forma derives, which git ignores.
const journalPath = ".forma/change.json"

// ErrCutShort refuses a change of a folder where an earlier one was cut short
// and cannot be put back without losing what a person wrote.
var ErrCutShort = errors.New("an earlier change was cut short")

// ErrFilesChanged refuses to write over a file that differs from the last
// commit.
var ErrFilesChanged = errors.New("files are not as the last commit holds them")

// Install writes the files into the project folder and makes one commit of
// exactly them. The caller holds the home's lock. Nothing is written when one of
// the files is not as Before says, or differs from the last commit and does not
// hold After already.
func Install(dir, message string, files []FileChange) (commitHash string, err error) {
	if err := ownRepository(dir); err != nil {
		return "", err
	}
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(journalPath))); !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%w in %s", ErrCutShort, dir)
	}
	if err := checkIdentity(dir); err != nil {
		return "", err
	}
	for ref, what := range inProgress {
		if _, err := quietGit(dir, "rev-parse", "--quiet", "--verify", ref); err == nil {
			return "", fmt.Errorf("%s is in progress in %s: finish it first", what, dir)
		}
	}
	var other []string
	for _, f := range files {
		now, err := readOptional(dir, f.Path)
		if err != nil {
			return "", err
		}
		differs, err := Differs(dir, f.Path)
		if err != nil {
			return "", err
		}
		if !same(now, f.Before) || differs && !same(now, f.After) {
			other = append(other, f.Path)
		}
	}
	if len(other) > 0 {
		return "", fmt.Errorf("%w: %s in %s: commit or restore them, then run the command again", ErrFilesChanged, strings.Join(other, ", "), dir)
	}
	defer holdSignals()()
	record, err := json.Marshal(journal{message, files})
	if err != nil {
		return "", err
	}
	if err := atomicfile.Write(filepath.Join(dir, filepath.FromSlash(journalPath)), record); err != nil {
		return "", err
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	for _, f := range files {
		if err = put(dir, f.Path, f.After); err != nil {
			break
		}
	}
	if err == nil {
		err = CommitFiles(dir, message, paths...)
	}
	if err != nil {
		if _, back := Recover(dir); back != nil {
			err = errors.Join(err, back)
		}
		return "", err
	}
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(journalPath))); err != nil {
		return "", err
	}
	return quietGit(dir, "rev-parse", "--verify", "HEAD^{commit}")
}

var inProgress = map[string]string{"MERGE_HEAD": "a merge", "CHERRY_PICK_HEAD": "a cherry-pick", "REVERT_HEAD": "a revert"}

// CutShort reports whether the folder holds the record of a change that has not
// ended.
func CutShort(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(journalPath)))
	return err == nil
}

// Recover ends a change of the folder that was cut short: with nothing to do
// when its commit was made, else by putting the files back. It returns what to
// tell the person, "" when there was nothing to put back. The caller holds the
// home's lock.
func Recover(dir string) (note string, err error) {
	record := filepath.Join(dir, filepath.FromSlash(journalPath))
	data, err := os.ReadFile(record)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var j journal
	if err := json.Unmarshal(data, &j); err != nil {
		return "", fmt.Errorf("%w in %s, and its record %s cannot be read: %v", ErrCutShort, dir, record, err)
	}
	// What the last commit holds says whether the change was made.
	made, unmade := true, true
	var other []string
	for _, f := range j.Files {
		head, err := headContent(dir, f.Path)
		if err != nil {
			return "", err
		}
		made = made && same(head, f.After)
		// A file that held the new content before is no sign either way.
		unmade = unmade && (same(head, f.Before) || same(f.Before, f.After))
		now, err := readOptional(dir, f.Path)
		if err != nil {
			return "", err
		}
		if !same(now, f.Before) && !same(now, f.After) {
			other = append(other, f.Path)
		}
	}
	if made {
		return "", os.Remove(record)
	}
	if !unmade || len(other) > 0 {
		what := strings.Join(other, ", ")
		if what == "" {
			what = "a later commit holds a part of it"
		}
		return "", fmt.Errorf("%w in %s and is not put back, so that nothing of yours is lost (%s): put the files as you want them, commit them, then delete %s",
			ErrCutShort, dir, what, record)
	}
	defer holdSignals()()
	var staged, added []string
	for _, f := range j.Files {
		if err := put(dir, f.Path, f.Before); err != nil {
			return "", err
		}
		removeTemporary(filepath.Join(dir, filepath.FromSlash(path.Dir(f.Path))))
		if f.Before == nil {
			added = append(added, f.Path)
		} else {
			staged = append(staged, f.Path)
		}
	}
	if len(added) > 0 {
		if _, err := quietGit(dir, append([]string{"rm", "--cached", "--quiet", "--ignore-unmatch", "--"}, added...)...); err != nil {
			return "", err
		}
	}
	if len(staged) > 0 {
		if _, err := quietGit(dir, append([]string{"reset", "--quiet", "HEAD", "--"}, staged...)...); err != nil {
			return "", err
		}
	}
	if err := os.Remove(record); err != nil {
		return "", err
	}
	return fmt.Sprintf("a change in %s was cut short: it is as it was before the change", dir), nil
}

// put makes a file hold data, or takes it away for nil with the folders that
// this empties, up to the folder of the project's graph or specs.
func put(dir, file string, data []byte) error {
	at := filepath.Join(dir, filepath.FromSlash(file))
	if data != nil {
		return atomicfile.Write(at, data)
	}
	if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for parent := path.Dir(file); strings.Contains(parent, "/"); parent = path.Dir(parent) {
		folder := filepath.Join(dir, filepath.FromSlash(parent))
		removeTemporary(folder)
		if os.Remove(folder) != nil { // it holds something
			break
		}
	}
	return nil
}

// removeTemporary takes away what a killed atomicfile.Write left.
func removeTemporary(folder string) {
	left, _ := filepath.Glob(filepath.Join(folder, ".forma-*"))
	for _, f := range left {
		_ = os.Remove(f)
	}
}

func readOptional(dir, file string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && data == nil {
		data = []byte{}
	}
	return data, err
}

// headContent is the file as the last commit holds it, nil when it does not.
func headContent(dir, file string) ([]byte, error) {
	if !hasCommit(dir) {
		return nil, nil
	}
	entry, err := quietGit(dir, "ls-tree", "HEAD", "--", file)
	if err != nil || entry == "" {
		return nil, err
	}
	out, err := GitCommand(dir, "cat-file", "blob", "HEAD:"+file).Output()
	if err != nil {
		return nil, fmt.Errorf("git in %s: read %s of the last commit: %w", dir, file, err)
	}
	if out == nil {
		out = []byte{}
	}
	return out, nil
}

func same(a, b []byte) bool { return (a == nil) == (b == nil) && bytes.Equal(a, b) }

// RecoverAll is Recover for every project of the home that a change left half
// made. It waits for a change that still runs.
func (h Home) RecoverAll() (notes []string, err error) {
	left, err := filepath.Glob(filepath.Join(h.projects(), "*", filepath.FromSlash(journalPath)))
	if err != nil || len(left) == 0 {
		return nil, err
	}
	unlock, err := h.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for _, record := range left {
		note, failed := Recover(filepath.Dir(filepath.Dir(record)))
		if note != "" {
			notes = append(notes, note)
		}
		err = errors.Join(err, failed)
	}
	return notes, err
}

// MadeBefore is the commit that made the change with this trailer, when every
// file it wrote is still as it left it, else "".
func MadeBefore(dir, trailer string) (string, error) {
	if !hasCommit(dir) {
		return "", nil
	}
	found, err := quietGit(dir, "log", "-1", "--format=%H", "--fixed-strings", "--grep="+trailer, "HEAD")
	if err != nil || found == "" {
		return "", err
	}
	list, err := quietGit(dir, "diff-tree", "--root", "--no-commit-id", "--name-only", "--no-renames", "-r", "-z", found)
	if err != nil {
		return "", err
	}
	for _, file := range strings.Split(list, "\x00") {
		if file == "" {
			continue
		}
		then, errThen := quietGit(dir, "rev-parse", "--verify", "--quiet", found+":"+file)
		now, errNow := quietGit(dir, "rev-parse", "--verify", "--quiet", "HEAD:"+file)
		if (errThen == nil) != (errNow == nil) || then != now {
			return "", nil
		}
		if differs, err := Differs(dir, file); err != nil || differs {
			return "", err
		}
	}
	return found, nil
}

// Head is the last commit of a folder, "" when it has none.
func Head(dir string) string {
	out, err := quietGit(dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return ""
	}
	return out
}

// FilesAtHead are the files under a path of a project folder as the last commit
// holds them, by their paths in the folder.
func FilesAtHead(dir, under string) (map[string][]byte, error) {
	out := map[string][]byte{}
	if !hasCommit(dir) {
		return out, nil
	}
	list, err := quietGit(dir, "ls-tree", "-r", "-z", "--name-only", "HEAD", "--", under)
	if err != nil {
		return nil, err
	}
	for _, file := range strings.Split(list, "\x00") {
		if file == "" {
			continue
		}
		if out[file], err = headContent(dir, file); err != nil {
			return nil, err
		}
	}
	return out, nil
}
