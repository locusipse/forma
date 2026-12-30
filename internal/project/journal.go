package project

// A change of several files of a project folder is made whole or not at all,
// though the process that makes it may be killed at any point. The old and the
// new content of every file is written down first. A later command that finds
// that record puts the old content back, unless the commit was made. It takes
// only those files out of git's index, and does nothing where a file holds
// something that is neither: that is a person's work. The home notes which
// folders hold such a record, wherever they are.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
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

// ErrBeingMade says that a change of a folder is not done and that another
// command holds the home's lock, so it is left to it.
var ErrBeingMade = fmt.Errorf("%w or is being made", ErrCutShort)

// changesFolder is the folder of the home that names the folders a change is
// being made in.
const changesFolder = "changes"

func (h Home) changeNote(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return filepath.Join(h.Dir, changesFolder, hex.EncodeToString(sum[:8]))
}

// CutShortError is the refusal for a folder that holds the record of a change,
// with the way out of it.
func CutShortError(dir string) error {
	return wayOut(dir, "")
}

func wayOut(dir, why string) error {
	if why != "" {
		why = " (" + why + ")"
	}
	return fmt.Errorf("%w in %s and is not put back%s, so that nothing of yours is lost: run the command again when nothing else works there; "+
		"if a git command was killed there, remove %s; else put the files as you want them, commit them, then delete %s",
		ErrCutShort, dir, why, filepath.Join(dir, ".git", "index.lock"), filepath.Join(dir, filepath.FromSlash(journalPath)))
}

// noLink fails when a file of the folder, or a folder it is in, is a link: it
// would be written somewhere else.
func noLink(dir, file string) error {
	at := dir
	for _, part := range strings.Split(file, "/") {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s is a link, and nothing is written through one", ErrFilesChanged, at)
		}
	}
	return nil
}

// ErrFilesChanged refuses to write over a file that differs from the last
// commit.
var ErrFilesChanged = errors.New("files are not as the last commit holds them")

// Install writes the files into the project folder and makes one commit of
// exactly them. The caller holds the home's lock. Nothing is written when one of
// the files is not as Before says, or differs from the last commit and does not
// hold After already.
func (h Home) Install(dir, message string, files []FileChange) (commitHash string, err error) {
	if err := ownRepository(dir); err != nil {
		return "", err
	}
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(journalPath))); err == nil {
		return "", CutShortError(dir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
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
		if err := noLink(dir, f.Path); err != nil {
			return "", err
		}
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
	note := h.changeNote(dir)
	if err := atomicfile.Write(note, []byte(dir)); err != nil {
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
		if _, back := h.Recover(dir); back != nil {
			err = errors.Join(err, back)
		}
		return "", err
	}
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(journalPath))); err != nil {
		return "", err
	}
	_ = os.Remove(note)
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
func (h Home) Recover(dir string) (note string, err error) {
	defer func() {
		if err == nil {
			_ = os.Remove(h.changeNote(dir))
		}
	}()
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
	// What the last commit holds says whether the change was made. Blobs are
	// compared as git stores them, whatever it does to line ends.
	made, unmade, err := inCommit(dir, j.Files)
	if err != nil {
		return "", wayOut(dir, err.Error())
	}
	if made {
		return "", os.Remove(record)
	}
	var other []string
	for _, f := range j.Files {
		now, err := readOptional(dir, f.Path)
		if err != nil {
			return "", err
		}
		if !same(now, f.Before) && !same(now, f.After) {
			other = append(other, f.Path)
		}
	}
	if !unmade || len(other) > 0 {
		what := strings.Join(other, ", ")
		if what == "" {
			what = "a later commit holds a part of it"
		}
		return "", wayOut(dir, what)
	}
	defer holdSignals()()
	// The index first. A git that outlived the command still holds its lock:
	// this then fails, and no file is put back under it.
	var staged, added []string
	for _, f := range j.Files {
		if f.Before == nil {
			added = append(added, f.Path)
		} else {
			staged = append(staged, f.Path)
		}
	}
	if len(added) > 0 {
		if _, err := quietGit(dir, append([]string{"rm", "--cached", "--quiet", "--ignore-unmatch", "--"}, added...)...); err != nil {
			return "", wayOut(dir, err.Error())
		}
	}
	if len(staged) > 0 {
		if _, err := quietGit(dir, append([]string{"reset", "--quiet", "HEAD", "--"}, staged...)...); err != nil {
			return "", wayOut(dir, err.Error())
		}
	}
	// It may have committed in between.
	if made, _, err = inCommit(dir, j.Files); err != nil {
		return "", wayOut(dir, err.Error())
	} else if made {
		return "", os.Remove(record)
	}
	for _, f := range j.Files {
		removeTemporary(filepath.Join(dir, filepath.FromSlash(path.Dir(f.Path))))
		now, err := readOptional(dir, f.Path)
		if err == nil && !same(now, f.Before) {
			err = put(dir, f.Path, f.Before)
		}
		if err != nil {
			return "", wayOut(dir, err.Error())
		}
	}
	if err := os.Remove(record); err != nil {
		return "", err
	}
	return fmt.Sprintf("a change in %s was cut short: it is as it was before the change", dir), nil
}

// inCommit reports whether the last commit holds every file as it is after the
// change, and whether it holds them all as before it.
func inCommit(dir string, files []FileChange) (made, unmade bool, err error) {
	made, unmade = true, true
	for _, f := range files {
		head := ""
		if hasCommit(dir) {
			entry, err := quietGit(dir, "ls-tree", "HEAD", "--", f.Path)
			if err != nil {
				return false, false, err
			}
			if fields := strings.Fields(entry); len(fields) > 2 {
				head = fields[2]
			}
		}
		before, err := blobOf(dir, f.Path, f.Before)
		if err != nil {
			return false, false, err
		}
		after, err := blobOf(dir, f.Path, f.After)
		if err != nil {
			return false, false, err
		}
		made = made && head == after
		// A file that held the new content before is no sign either way.
		unmade = unmade && (head == before || before == after)
	}
	return made, unmade, nil
}

// blobOf is the hash git would give data at the path, "" for no file.
func blobOf(dir, file string, data []byte) (string, error) {
	if data == nil {
		return "", nil
	}
	cmd := GitCommand(dir, "hash-object", "--stdin", "--path="+file)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git in %s: hash %s: %w", dir, file, err)
	}
	return strings.TrimSpace(string(out)), nil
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

// RecoverAll is Recover for every folder a change left half made: those the
// home notes, wherever they are, and its projects. It waits for a change that
// still runs.
func (h Home) RecoverAll() (notes []string, err error) {
	if len(h.cutShort()) == 0 {
		return nil, nil
	}
	unlock, err := h.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for _, dir := range h.cutShort() {
		note, failed := h.Recover(dir)
		if note != "" {
			notes = append(notes, note)
		}
		err = errors.Join(err, failed)
	}
	return notes, err
}

// cutShort are the folders that hold the record of a change. Folders are listed
// and read by name: no path is taken as a pattern.
func (h Home) cutShort() []string {
	var dirs []string
	if entries, err := os.ReadDir(h.projects()); err == nil {
		for _, e := range entries {
			dirs = append(dirs, filepath.Join(h.projects(), e.Name()))
		}
	}
	if entries, err := os.ReadDir(filepath.Join(h.Dir, changesFolder)); err == nil {
		for _, e := range entries {
			if dir, err := os.ReadFile(filepath.Join(h.Dir, changesFolder, e.Name())); err == nil {
				dirs = append(dirs, string(dir))
			}
		}
	}
	slices.Sort(dirs)
	return slices.DeleteFunc(slices.Compact(dirs), func(dir string) bool { return !filepath.IsAbs(dir) || !CutShort(dir) })
}

// RecoverDir is Recover for one folder, waiting for the home's lock.
func (h Home) RecoverDir(dir string) (note string, err error) {
	if !CutShort(dir) {
		return "", nil
	}
	unlock, err := h.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	return h.Recover(dir)
}

// RecoverIfFree is RecoverDir for a reader, which does not wait: where another
// command holds the lock the folder is left to it, with ErrBeingMade.
func (h Home) RecoverIfFree(dir string) (note string, err error) {
	if !CutShort(dir) {
		return "", nil
	}
	unlock, free, err := h.tryLock()
	if err != nil {
		return "", err
	}
	if !free {
		return "", fmt.Errorf("a change of %s is not done: ask again: %w", dir, ErrBeingMade)
	}
	defer unlock()
	return h.Recover(dir)
}

// MadeBefore is the last commit that made the change with this trailer, "" when
// none did, and whether every file it wrote is still as it left it.
func MadeBefore(dir, trailer string) (commit string, stands bool, err error) {
	if !hasCommit(dir) {
		return "", false, nil
	}
	found, err := quietGit(dir, "log", "-1", "--format=%H", "--fixed-strings", "--grep="+trailer, "HEAD")
	if err != nil || found == "" {
		return "", false, err
	}
	list, err := quietGit(dir, "diff-tree", "--root", "--no-commit-id", "--name-only", "--no-renames", "-r", "-z", found)
	if err != nil {
		return "", false, err
	}
	for _, file := range strings.Split(list, "\x00") {
		if file == "" {
			continue
		}
		then, errThen := quietGit(dir, "rev-parse", "--verify", "--quiet", found+":"+file)
		now, errNow := quietGit(dir, "rev-parse", "--verify", "--quiet", "HEAD:"+file)
		if (errThen == nil) != (errNow == nil) || then != now {
			return found, false, nil
		}
		if differs, err := Differs(dir, file); err != nil || differs {
			return found, false, err
		}
	}
	return found, true, nil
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
