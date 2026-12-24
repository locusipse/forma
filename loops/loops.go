// Package loops is the folder of workflows that Forma ships for Centurion:
// extract, which draws a graph from existing code, and build, which builds the
// units of a graph.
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
	Build       = Prefix + "/build"
	buildUnit   = Prefix + "/build-unit"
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
	//go:embed build/build/bundle.json
	buildBundle []byte
	//go:embed build/build/build.lua
	buildScript []byte
	//go:embed build/unit/bundle.json
	unitBundle []byte
	//go:embed build/unit/unit.lua
	unitScript []byte
	//go:embed build/turn/turn.lua
	turnScript []byte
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

// Write writes the folder into the home, for the forma program. Both paths are
// absolute, have no symbolic link and exist. A file that is as it should be is
// left alone. The caller holds the home's lock, so that two runs do not mix
// their files.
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
		whole := strings.NewReplacer("--[[common]]\n", string(commonScript), "--[[turn]]\n", turnText()).Replace(string(script))
		return []byte(strings.NewReplacer(pairs...).Replace(whole))
	}
	jsonText := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b[1 : len(b)-1])
	}
	manifest := func(source []byte, script []byte) ([]byte, uint64) {
		out := []byte(strings.NewReplacer(programMark, jsonText(program), homeMark, jsonText(home)).Replace(string(source)))
		sum := sha256.Sum256(append(append(bytes.Clone(out), 0), script...))
		// 48 bits: a whole number every reader of JSON holds, and never 0.
		version := binary.BigEndian.Uint64(sum[:8])>>16 | 1
		return bytes.Replace(out, []byte(`"version": 1,`), []byte(`"version": `+strconv.FormatUint(version, 10)+`,`), 1), version
	}

	draftLua := fill(draftScript)
	draftJSON, draftVersion := manifest(draftBundle, draftLua)
	extractLua := fill(extractScript, draft+"@1", draft+"@"+strconv.FormatUint(draftVersion, 10))
	extractJSON, extractVersion := manifest(extractBundle, extractLua)

	unitLua := fill(unitScript)
	unitJSON, unitVersion := manifest(unitBundle, unitLua)
	buildLua := fill(buildScript, buildUnit+"@1", buildUnit+"@"+strconv.FormatUint(unitVersion, 10))
	buildJSON, buildVersion := manifest(buildBundle, buildLua)

	files := []struct {
		path    string
		content []byte
	}{
		{"workflows.json", []byte(`{"schema_version": 1, "prefix": "` + Prefix + "\"}\n")},
		{"extract-draft/draft.lua", draftLua},
		{"extract-draft/bundle.json", draftJSON},
		{"extract/extract.lua", extractLua},
		{"extract/bundle.json", extractJSON},
		{"build-unit/unit.lua", unitLua},
		{"build-unit/bundle.json", unitJSON},
		{"build/build.lua", buildLua},
		{"build/bundle.json", buildJSON},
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
	return Folder{Path: dir, Prefix: Prefix, Workflows: []Workflow{{Extract, extractVersion}, {draft, draftVersion}, {Build, buildVersion}, {buildUnit, unitVersion}}}, nil
}

// turnText is the model turn of a build, as the script of the turn has it
// between its two marks.
func turnText() string {
	_, after, _ := strings.Cut(string(turnScript), "-- @turn\n")
	text, _, _ := strings.Cut(after, "-- @main\n")
	return text
}
