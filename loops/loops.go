// Package loops is the folder of workflows that Forma ships for Centurion:
// extract, which draws a graph from existing code.
//
// Centurion grants absolute paths and never changes an installed name and
// version. So the folder is written into Forma's home with the paths of this
// machine, and each workflow's version is made from all it holds: another
// program path, home or release of Forma is another version.
package loops

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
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
	draft       = Prefix + "/extract-draft"
	FolderName  = "workflows"
	programMark = "/REPLACE/WITH/FORMA/PROGRAM"
	homeMark    = "/REPLACE/WITH/FORMA/HOME"
)

var (
	//go:embed extract/extract/bundle.json
	extractBundle []byte
	//go:embed extract/extract/extract.lua
	extractScript []byte
	//go:embed extract/draft/bundle.json
	draftBundle []byte
	//go:embed extract/draft/draft.lua
	draftScript []byte
	//go:embed common.lua
	commonScript []byte
)

// A Workflow is one workflow of the folder.
type Workflow struct {
	Name    string `json:"name"`
	Version uint64 `json:"version"`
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
	fill := func(script []byte, more ...string) []byte {
		pairs := append([]string{programMark, lua.Replace(program), homeMark, lua.Replace(home)}, more...)
		// What scripts share is written into each: a bundle has one file.
		whole := strings.NewReplacer("--[[common]]\n", string(commonScript)).Replace(string(script))
		return []byte(strings.NewReplacer(pairs...).Replace(whole))
	}
	jsonText := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b[1 : len(b)-1])
	}
	// A manifest is written with the paths of this machine, then given its
	// version, which is of what it then says.
	manifest := func(of string, source, script []byte) ([]byte, uint64, error) {
		out := []byte(strings.NewReplacer(programMark, jsonText(program), homeMark, jsonText(home)).Replace(string(source)))
		const one = `"version": 1,`
		if !bytes.Contains(out, []byte(one)) {
			return nil, 0, fmt.Errorf("%s's manifest does not say %s", of, strings.TrimSuffix(one, ","))
		}
		version := versionOf(out, script)
		return bytes.Replace(out, []byte(one), []byte(`"version": `+strconv.FormatUint(version, 10)+`,`), 1), version, nil
	}

	// The draft is written first: extract names its version, in its script and
	// in its manifest, so extract's own version covers the draft's.
	draftLua := fill(draftScript)
	draftJSON, draftVersion, err := manifest("extract-draft", draftBundle, draftLua)
	if err != nil {
		return Folder{}, err
	}
	was, named := draft+"@1", draft+"@"+strconv.FormatUint(draftVersion, 10)
	if !bytes.Contains(extractBundle, []byte(`"`+was+`"`)) {
		return Folder{}, fmt.Errorf("extract's manifest does not name %s", was)
	}
	if !bytes.Contains(extractScript, []byte(`"`+was+`"`)) {
		return Folder{}, fmt.Errorf("extract's script does not name %s", was)
	}
	extractLua := fill(extractScript, was, named)
	extractJSON, extractVersion, err := manifest("extract",
		bytes.ReplaceAll(extractBundle, []byte(`"`+was+`"`), []byte(`"`+named+`"`)), extractLua)
	if err != nil {
		return Folder{}, err
	}

	files := []struct {
		path    string
		content []byte
	}{
		{"workflows.json", []byte(`{"schema_version": 1, "prefix": "` + Prefix + "\"}\n")},
		{"extract-draft/draft.lua", draftLua},
		{"extract-draft/bundle.json", draftJSON},
		{"extract/extract.lua", extractLua},
		{"extract/bundle.json", extractJSON},
	}
	for _, f := range files {
		file := filepath.Join(dir, filepath.FromSlash(f.path))
		have, err := os.ReadFile(file)
		if err == nil && bytes.Equal(have, f.content) {
			continue
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Folder{}, err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return Folder{}, err
		}
		if err := atomicfile.Write(file, f.content); err != nil {
			return Folder{}, fmt.Errorf("write %s: %w", file, err)
		}
	}
	if err := removeRetired(dir); err != nil {
		return Folder{}, fmt.Errorf("remove the workflows that are no more: %w", err)
	}
	return Folder{Path: dir, Prefix: Prefix, Workflows: []Workflow{{Extract, extractVersion}, {draft, draftVersion}}}, nil
}
