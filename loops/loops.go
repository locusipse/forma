// Package loops is the folder of workflows that Forma ships for Centurion:
// extract, which draws a graph from existing code, queue, which works a
// graph's open questions and proposals, intake, which works its new drops into
// it, repair and catch-up, which mend and bring forward the links between
// projects, and onboard, which makes projects of a folder of repositories.
//
// Centurion grants absolute paths and never changes an installed name and
// version. So the folder is written into Forma's home, extract with the paths of
// this machine, and each workflow's version is made from all it holds: another
// program path, home or release of Forma is another version. Queue and intake
// take the project's folder and the program as input, which the grants of a run
// are filled from, so they are installed once for all projects.
package loops

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/locusipse/forma/internal/atomicfile"
)

// The names of the folder.
const (
	Prefix      = "forma"
	Extract     = Prefix + "/extract"
	Queue       = Prefix + "/queue"
	Intake      = Prefix + "/intake"
	Repair      = Prefix + "/repair"
	CatchUp     = Prefix + "/catch-up"
	Onboard     = Prefix + "/onboard"
	FolderName  = "workflows"
	programMark = "/REPLACE/WITH/FORMA/PROGRAM"
	homeMark    = "/REPLACE/WITH/FORMA/HOME"
)

var (
	//go:embed common.lua
	commonScript []byte
	//go:embed extract/extract/bundle.json extract/extract/extract.lua extract/draft/bundle.json extract/draft/draft.lua
	//go:embed queue/queue/bundle.json queue/queue/queue.lua queue/brief/bundle.json queue/brief/brief.lua
	//go:embed queue/group/bundle.json queue/group/group.lua
	//go:embed intake/intake/bundle.json intake/intake/intake.lua intake/draft/bundle.json intake/draft/draft.lua
	//go:embed repair/repair/bundle.json repair/repair/main.lua repair/propose/bundle.json repair/propose/main.lua
	//go:embed catch-up/catch-up/bundle.json catch-up/catch-up/main.lua catch-up/draft/bundle.json catch-up/draft/main.lua
	//go:embed onboard/onboard/bundle.json onboard/onboard/main.lua onboard/propose/bundle.json onboard/propose/main.lua
	embedded embed.FS

	// sources is where the files of the workflows are read; a test changes one.
	sources fs.FS = embedded
)

// A written workflow: its name in the folder, where its files are here, and
// the workflows it starts.
type source struct {
	name, dir, script string
	children          []string
}

// written is the workflows of the folder, each after those it starts: a
// workflow names the version of its child, so its own version covers it.
var written = []source{
	{"extract-draft", "extract/draft", "draft.lua", nil},
	{"extract", "extract/extract", "extract.lua", []string{"extract-draft"}},
	{"queue-brief", "queue/brief", "brief.lua", nil},
	{"queue-group", "queue/group", "group.lua", nil},
	{"queue", "queue/queue", "queue.lua", []string{"queue-brief", "queue-group"}},
	{"intake-draft", "intake/draft", "draft.lua", nil},
	{"intake", "intake/intake", "intake.lua", []string{"intake-draft"}},
	{"repair-propose", "repair/propose", "main.lua", nil},
	{"repair", "repair/repair", "main.lua", []string{"repair-propose"}},
	{"catch-up-draft", "catch-up/draft", "main.lua", nil},
	{"catch-up", "catch-up/catch-up", "main.lua", []string{"catch-up-draft"}},
	{"onboard-propose", "onboard/propose", "main.lua", nil},
	{"onboard", "onboard/onboard", "main.lua", []string{"onboard-propose"}},
}

// listed is the order in which the folder's workflows are told: extract first.
var listed = []string{"extract", "extract-draft", "queue", "queue-brief", "queue-group", "intake", "intake-draft",
	"repair", "repair-propose", "catch-up", "catch-up-draft", "onboard", "onboard-propose"}

// A Workflow is one workflow of the folder.
type Workflow struct {
	Name    string `json:"name"`
	Version uint64 `json:"version"`
	Files   []File `json:"files"` // those of its folder, in order of their paths
}

// A File is one file of a workflow as it was written.
type File struct {
	Path   string `json:"path"`   // under the workflow's folder
	SHA256 string `json:"sha256"` // of the bytes written, in hex
}

// A Folder is the written folder.
type Folder struct {
	Path      string     `json:"path"`
	Prefix    string     `json:"prefix"`
	Workflows []Workflow `json:"workflows"` // extract is the first
}

// Config is the lines of Centurion's config.toml that list the folder.
func (f Folder) Config() string {
	return "[workflow_folder.\"" + Prefix + "\"]\npath = " + strconv.Quote(f.Path)
}

// retired is the workflows the folder held once: the folder of each, under the
// same name, and its script.
var retired = map[string]string{"build": "build.lua", "build-unit": "unit.lua"}

// versionOf is the version written into a manifest, of the manifest with the
// version 1 and the script beside it, both as written.
func versionOf(manifest, script []byte) uint64 {
	sum := sha256.Sum256(append(append(bytes.Clone(manifest), 0), script...))
	// 48 bits: a whole number every reader of JSON holds, and never 0.
	return binary.BigEndian.Uint64(sum[:8])>>16 | 1
}

// removeRetired removes the folder of a workflow that is no longer written,
// which Centurion would still load. A folder that is not what was written there
// is left alone: one that holds anything but its two files, whose bundle names
// another workflow, or where either file was changed since. The version in the
// bundle is of both files as they were written, whatever paths they hold.
func removeRetired(dir string) error {
	for name, script := range retired {
		folder := filepath.Join(dir, name)
		if info, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
			continue
		} else if err != nil {
			return err
		}
		entries, err := os.ReadDir(folder)
		if err != nil {
			return err
		}
		if len(entries) != 2 || slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
			return !e.Type().IsRegular() || e.Name() != script && e.Name() != "bundle.json"
		}) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(folder, "bundle.json"))
		if err != nil {
			return err
		}
		var bundle struct {
			Name, Entry string
			Version     uint64
		}
		if json.Unmarshal(data, &bundle) != nil || bundle.Name != name || bundle.Entry != script {
			continue
		}
		source, err := os.ReadFile(filepath.Join(folder, script))
		if err != nil {
			return err
		}
		written := []byte(`"version": ` + strconv.FormatUint(bundle.Version, 10) + `,`)
		if versionOf(bytes.Replace(data, written, []byte(`"version": 1,`), 1), source) != bundle.Version {
			continue
		}
		if err := os.RemoveAll(folder); err != nil {
			return err
		}
	}
	return nil
}

// Write writes the folder into the home, for the forma program. Both paths are
// absolute, have no symbolic link and exist. A file that is as it should be is
// left alone, and the folders of workflows that are no more are removed. The
// caller holds the home's lock, so that two runs do not mix their files.
func Write(home, program string) (Folder, error) {
	for _, p := range []string{home, program} {
		if !filepath.IsAbs(p) || strings.ContainsFunc(p, unicode.IsControl) {
			return Folder{}, fmt.Errorf("%q cannot be granted: it is not a plain absolute path", p)
		}
	}
	dir := filepath.Join(home, FolderName)
	// A path in a Lua string: quotes and backslashes are all that need an escape.
	lua := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	jsonText := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b[1 : len(b)-1])
	}

	type file struct {
		path    string
		content []byte
	}
	files := []file{{"workflows.json", []byte(`{"schema_version": 1, "prefix": "` + Prefix + "\"}\n")}}
	versions := map[string]uint64{}
	hashes := map[string][]File{}
	for _, w := range written {
		bundle, err := fs.ReadFile(sources, w.dir+"/bundle.json")
		if err != nil {
			return Folder{}, err
		}
		script, err := fs.ReadFile(sources, w.dir+"/"+w.script)
		if err != nil {
			return Folder{}, err
		}
		// What scripts share is written into each: a bundle has one file.
		script = bytes.ReplaceAll(script, []byte("--[[common]]\n"), commonScript)
		// A child is named at version 1 here, and written at its own.
		for _, child := range w.children {
			was := `"` + Prefix + "/" + child + `@1"`
			named := `"` + Prefix + "/" + child + "@" + strconv.FormatUint(versions[child], 10) + `"`
			if !bytes.Contains(bundle, []byte(was)) || !bytes.Contains(script, []byte(was)) {
				return Folder{}, fmt.Errorf("%s does not name %s in its manifest and its script", w.name, was)
			}
			bundle = bytes.ReplaceAll(bundle, []byte(was), []byte(named))
			script = bytes.ReplaceAll(script, []byte(was), []byte(named))
		}
		script = []byte(strings.NewReplacer(programMark, lua.Replace(program), homeMark, lua.Replace(home)).Replace(string(script)))
		// A manifest is written with the paths of this machine, then given its
		// version, which is of what it then says.
		bundle = []byte(strings.NewReplacer(programMark, jsonText(program), homeMark, jsonText(home)).Replace(string(bundle)))
		const one = `"version": 1,`
		if !bytes.Contains(bundle, []byte(one)) {
			return Folder{}, fmt.Errorf("%s's manifest does not say %s", w.name, strings.TrimSuffix(one, ","))
		}
		versions[w.name] = versionOf(bundle, script)
		bundle = bytes.Replace(bundle, []byte(one), []byte(`"version": `+strconv.FormatUint(versions[w.name], 10)+`,`), 1)
		// The manifest last: a write that stops between the two leaves the old
		// version, which Centurion refuses with another script, and not the new
		// one, which it would keep with the old script.
		for _, f := range []file{{w.script, script}, {"bundle.json", bundle}} {
			files = append(files, file{w.name + "/" + f.path, f.content})
			hashes[w.name] = append(hashes[w.name], File{f.path, fmt.Sprintf("%x", sha256.Sum256(f.content))})
		}
		slices.SortFunc(hashes[w.name], func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	}

	for _, f := range files {
		at := filepath.Join(dir, filepath.FromSlash(f.path))
		have, err := os.ReadFile(at)
		if err == nil && bytes.Equal(have, f.content) {
			continue
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Folder{}, err
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return Folder{}, err
		}
		if err := atomicfile.Write(at, f.content); err != nil {
			return Folder{}, fmt.Errorf("write %s: %w", at, err)
		}
	}
	if err := removeRetired(dir); err != nil {
		return Folder{}, fmt.Errorf("remove the workflows that are no more: %w", err)
	}
	folder := Folder{Path: dir, Prefix: Prefix}
	for _, name := range listed {
		folder.Workflows = append(folder.Workflows, Workflow{Prefix + "/" + name, versions[name], hashes[name]})
	}
	return folder, nil
}
