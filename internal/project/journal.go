package project

// A change of several files of a project folder is made whole or not at all,
// though the process that makes it may be killed at any point. The old and the
// new content of every file is written down first, in Forma's home: what a
// recovery writes and removes is only ever what this home wrote down, never
// something that came with a folder, as with a cloned repository. The folder
// holds a mark of it, which names that record. A later command that finds both
// puts the old content back, unless the commit was made. It takes only those
// files out of git's index, stays inside the graph and the specs, and does
// nothing where a file holds something that is neither: that is a person's
// work.
import (
	"bytes"
	"crypto/rand"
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
	"strconv"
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

// A journal is the record of a change, in the home. Folder is where it is made:
// a path in the home where the folder is in it, so that a home can be moved.
type journal struct {
	ID      string       `json:"id"`
	Folder  string       `json:"folder"`
	Message string       `json:"message"`
	Files   []FileChange `json:"files"`
}

// A mark says in a project folder that a change of it is being made, and which
// record of which home it is. Nothing else of it is read.
type mark struct {
	Change string `json:"change"`
}

// journalPath is the mark, in the folder of what Forma derives, which git
// ignores.
const journalPath = ".forma/change.json"

// designFolders are what a change writes in: nothing else is written or removed.
var designFolders = []string{"graph/", "generated/specs/"}

// inDesign fails for a path of a record that is not a file of the design, or
// that a link leads elsewhere.
func inDesign(dir, file string) error {
	ok := file == path.Clean(file) && filepath.IsLocal(filepath.FromSlash(file)) && !strings.Contains(file, "\\") &&
		slices.ContainsFunc(designFolders, func(folder string) bool { return strings.HasPrefix(file, folder) }) &&
		!slices.ContainsFunc(strings.Split(file, "/"), func(part string) bool { return strings.EqualFold(part, ".git") })
	if !ok {
		return fmt.Errorf("%w: %q is not a file of the graph or the specs", ErrFilesChanged, file)
	}
	return noLink(dir, file)
}

// ErrCutShort refuses a change of a folder where an earlier one was cut short
// and cannot be put back without losing what a person wrote.
var ErrCutShort = errors.New("an earlier change was cut short")

// ErrBeingMade says that a change of a folder is not done and that another
// command holds the home's lock, so it is left to it.
var ErrBeingMade = fmt.Errorf("%w or is being made", ErrCutShort)

// changesFolder is the folder of the home that holds the records.
const changesFolder = "changes"

// folderKey is how the home names a folder: by the path it resolves to, from
// the home where the folder is in it.
func (h Home) folderKey(dir string) string {
	resolve := func(p string) string {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return Canonical(p)
	}
	at := resolve(dir)
	if rel, err := filepath.Rel(resolve(h.Dir), at); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}
	return at
}

// folderAt is the folder a key names.
func (h Home) folderAt(key string) string {
	if filepath.IsAbs(key) {
		return key
	}
	return filepath.Join(h.Dir, filepath.FromSlash(key))
}

// changeFile is the home's record of a change of the folder.
func (h Home) changeFile(dir string) string {
	sum := sha256.Sum256([]byte(h.folderKey(dir)))
	return filepath.Join(h.Dir, changesFolder, hex.EncodeToString(sum[:8])+".json")
}

func readJournal(file string) (journal, error) {
	var j journal
	data, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(data, &j)
	}
	return j, err
}

// foreign is the refusal for a folder that holds the mark of a change that this
// home did not begin.
func foreign(dir string) error {
	return fmt.Errorf("%w or is being made: %s marks a change that this Forma home did not begin, and it is left alone: "+
		"if another Forma home was changing the folder, run a command with that one; else delete the file",
		ErrCutShort, filepath.Join(dir, filepath.FromSlash(journalPath)))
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

// NoLink fails when a part of the path of a file in a folder is a link.
func NoLink(dir, file string) error { return noLink(dir, file) }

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
	if err := noLink(dir, journalPath); err != nil {
		return "", err
	}
	for _, f := range files {
		if err := inDesign(dir, f.Path); err != nil {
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
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	id := hex.EncodeToString(random)
	record, err := json.Marshal(journal{id, h.folderKey(dir), message, files})
	if err != nil {
		return "", err
	}
	marked, err := json.Marshal(mark{id})
	if err != nil {
		return "", err
	}
	kept, made := h.changeFile(dir), filepath.Join(dir, filepath.FromSlash(journalPath))
	if err := atomicfile.Write(kept, record); err != nil {
		return "", err
	}
	if err := atomicfile.Write(made, marked); err != nil {
		return "", errors.Join(err, os.Remove(kept))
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
	if err := h.ended(dir); err != nil {
		return "", err
	}
	return quietGit(dir, "rev-parse", "--verify", "HEAD^{commit}")
}

var inProgress = map[string]string{"MERGE_HEAD": "a merge", "CHERRY_PICK_HEAD": "a cherry-pick", "REVERT_HEAD": "a revert"}

// CutShort reports whether the folder holds the mark of a change that has not
// ended.
func CutShort(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(journalPath)))
	return err == nil
}

// Recover ends a change of the folder that was cut short: with nothing to do
// when its commit was made, else by putting the files back. It returns what to
// tell the person, "" when there was nothing to put back. It acts only on a
// record of this home that the folder's mark names. The caller holds the home's
// lock.
func (h Home) Recover(dir string) (note string, err error) {
	kept, at := h.changeFile(dir), filepath.Join(dir, filepath.FromSlash(journalPath))
	j, err := readJournal(kept)
	marked := CutShort(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist) && marked:
		return "", foreign(dir)
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", wayOut(dir, fmt.Sprintf("its record %s cannot be read: %v", kept, err))
	case !marked:
		// Nothing was written yet, or a person ended it.
		return "", os.Remove(kept)
	}
	if err := noLink(dir, journalPath); err != nil {
		return "", wayOut(dir, err.Error())
	}
	var m mark
	if data, err := os.ReadFile(at); err != nil || json.Unmarshal(data, &m) != nil || m.Change != j.ID {
		return "", foreign(dir)
	}
	// Before anything is written or removed.
	for _, f := range j.Files {
		if err := inDesign(dir, f.Path); err != nil {
			return "", wayOut(dir, err.Error())
		}
	}
	// What the last commit holds says whether the change was made. Blobs are
	// compared as git stores them, whatever it does to line ends.
	made, unmade, err := inCommit(dir, j.Files)
	if err != nil {
		return "", wayOut(dir, err.Error())
	}
	if made {
		return "", h.madeAll(dir, j.Files)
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
		if _, err := quietGit(dir, append([]string{"--literal-pathspecs", "rm", "--cached", "--quiet", "--ignore-unmatch", "--"}, added...)...); err != nil {
			return "", wayOut(dir, err.Error())
		}
	}
	if len(staged) > 0 {
		if _, err := quietGit(dir, append([]string{"--literal-pathspecs", "reset", "--quiet", "HEAD", "--"}, staged...)...); err != nil {
			return "", wayOut(dir, err.Error())
		}
	}
	// It may have committed in between.
	if made, _, err = inCommit(dir, j.Files); err != nil {
		return "", wayOut(dir, err.Error())
	} else if made {
		return "", h.madeAll(dir, j.Files)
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
	if err := h.ended(dir); err != nil {
		return "", err
	}
	return fmt.Sprintf("a change in %s was cut short: it is as it was before the change", dir), nil
}

// ended takes away the mark of a change and then its record.
func (h Home) ended(dir string) error {
	for _, file := range []string{filepath.Join(dir, filepath.FromSlash(journalPath)), h.changeFile(dir)} {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// madeAll ends a change whose commit was made. A commit that came after the
// files were taken out of the index leaves them staged as deleted, and the next
// commit of a person would remove them: those are set as the last commit is.
func (h Home) madeAll(dir string, files []FileChange) error {
	args := []string{"--literal-pathspecs", "diff", "--cached", "--name-only", "--no-renames", "--diff-filter=D", "-z", "HEAD", "--"}
	for _, f := range files {
		args = append(args, f.Path)
	}
	out, err := quietGit(dir, args...)
	if err != nil {
		return wayOut(dir, err.Error())
	}
	gone := strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
	if len(gone) > 0 {
		if _, err := quietGit(dir, append([]string{"--literal-pathspecs", "reset", "--quiet", "HEAD", "--"}, gone...)...); err != nil {
			return wayOut(dir, err.Error())
		}
	}
	return h.ended(dir)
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
// home has a record of, wherever they are, and its projects. It waits for a change that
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

// cutShort are the folders that the home has a record of, and its projects that
// hold a mark. Folders are listed and read by name: no path is taken as a
// pattern.
func (h Home) cutShort() []string {
	var dirs []string
	if entries, err := os.ReadDir(h.projects()); err == nil {
		for _, e := range entries {
			if dir := filepath.Join(h.projects(), e.Name()); CutShort(dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(h.Dir, changesFolder)); err == nil {
		for _, e := range entries {
			j, err := readJournal(filepath.Join(h.Dir, changesFolder, e.Name()))
			if err != nil || j.Folder == "" {
				continue
			}
			// A folder that is away keeps its record.
			if dir := h.folderAt(j.Folder); isDir(dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	slices.SortFunc(dirs, func(a, b string) int { return strings.Compare(h.folderKey(a), h.folderKey(b)) })
	return slices.CompactFunc(dirs, func(a, b string) bool { return h.folderKey(a) == h.folderKey(b) })
}

func isDir(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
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
	if !hasCommit(dir) {
		return map[string][]byte{}, nil
	}
	return FilesAt(dir, "HEAD", under)
}

// FilesAt are the files under a path of a project folder as a commit holds them.
// One git process reads them all.
func FilesAt(dir, commit, under string) (map[string][]byte, error) {
	list, err := quietGit(dir, "ls-tree", "-r", "-z", commit, "--", under)
	if err != nil {
		return nil, err
	}
	var files []string
	var wanted strings.Builder
	for _, entry := range strings.Split(list, "\x00") {
		// mode, type and hash, a tab, the name
		about, file, found := strings.Cut(entry, "\t")
		if fields := strings.Fields(about); found && len(fields) == 3 {
			files = append(files, file)
			wanted.WriteString(fields[2] + "\n")
		}
	}
	// not git(), which trims the line ends of what it reads
	cmd := GitCommand(dir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(wanted.String())
	read, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git in %s: read %s of %s: %w", dir, under, commit, err)
	}
	// Each answer is a line, "hash type size", the content and a line end.
	out := map[string][]byte{}
	for _, file := range files {
		head, rest, found := bytes.Cut(read, []byte("\n"))
		fields := strings.Fields(string(head))
		size := -1
		if found && len(fields) == 3 {
			size, _ = strconv.Atoi(fields[2])
		}
		if size < 0 || size >= len(rest) {
			return nil, fmt.Errorf("git in %s: read %s of %s: %s", dir, file, commit, head)
		}
		out[file], read = rest[:size:size], rest[size+1:]
	}
	return out, nil
}
