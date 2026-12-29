package loops

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Centurion refuses a file that changes under an installed version, so what
// changes what a folder holds changes its versions.
func TestAVersionFollowsWhatItsWorkflowHolds(t *testing.T) {
	home := t.TempDir()
	first, err := Write(home, "/opt/one/forma")
	if err != nil {
		t.Fatal(err)
	}
	same, err := Write(home, "/opt/one/forma")
	if err != nil || !slices.Equal(same.Workflows, first.Workflows) {
		t.Fatal(same, err)
	}
	moved, err := Write(home, `/opt/two "quoted"/forma`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range moved.Workflows {
		// The draft names no path, so its version stays.
		if changed := moved.Workflows[i].Version != first.Workflows[i].Version; changed != (moved.Workflows[i].Name != draft) {
			t.Errorf("%s: %v then %v", moved.Workflows[i].Name, first.Workflows[i], moved.Workflows[i])
		}
	}
	script, err := os.ReadFile(filepath.Join(home, FolderName, "extract", "extract.lua"))
	if err != nil || !strings.Contains(string(script), `local FORMA = "/opt/two \"quoted\"/forma"`) {
		t.Fatal(err, "the program's path is not written as a string of Lua")
	}
	// Every mark of a script is filled in.
	scripts, err := filepath.Glob(filepath.Join(home, FolderName, "*", "*.lua"))
	if err != nil || len(scripts) != 2 {
		t.Fatal(scripts, err)
	}
	for _, file := range scripts {
		b, err := os.ReadFile(file)
		if err != nil || strings.Contains(string(b), "--[[") || strings.Contains(string(b), "/REPLACE/") {
			t.Error(file, err, "holds a mark")
		}
	}
	if _, err := Write(home, "forma"); err == nil {
		t.Error("a path that is not absolute was granted")
	}
}

// Centurion loads every folder, so those of workflows that are no more go, and
// nothing else does.
func TestWriteRemovesTheFoldersOfWorkflowsThatAreNoMore(t *testing.T) {
	// The two files of a workflow as they were written: the version is of both.
	written := func(name, script, source string) map[string]string {
		bundle := `{"schema_version": 1, "name": "` + name + `", "version": 1, "entry": "` + script + `", "programs": ["/opt/old/forma"]}`
		sum := sha256.Sum256([]byte(bundle + "\x00" + source))
		version := strconv.FormatUint(binary.BigEndian.Uint64(sum[:8])>>16|1, 10)
		return map[string]string{script: source, "bundle.json": strings.Replace(bundle, `"version": 1,`, `"version": `+version+`,`, 1)}
	}
	build := written("build", "build.lua", `local FORMA = "/opt/old/forma"`)
	unit := written("build-unit", "unit.lua", "return 1")
	with := func(file, text string) map[string]string {
		files := maps.Clone(build)
		files[file] = text
		return files
	}
	for _, c := range []struct {
		name  string
		files map[string]string // of the folder "build"
		goes  bool
	}{
		{"as written", build, true},
		{"with an edited script", with("build.lua", `local FORMA = "/opt/old/forma" -- mine`), false},
		{"with an edited bundle", with("bundle.json", strings.Replace(build["bundle.json"], "/opt/old", "/opt/new", 1)), false},
		{"with a file of a person", with("notes.txt", ""), false},
		{"of another workflow", written("mine", "build.lua", "return 1"), false},
		{"with another script", written("build", "main.lua", "return 1"), false},
		{"with a bundle that is not JSON", with("bundle.json", "{"), false},
		{"with no bundle", map[string]string{"build.lua": ""}, false},
	} {
		home := t.TempDir()
		folder := filepath.Join(home, FolderName)
		for dir, files := range map[string]map[string]string{"build": c.files, "build-unit": unit, "kept": build} {
			if err := os.MkdirAll(filepath.Join(folder, dir), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, text := range files {
				if err := os.WriteFile(filepath.Join(folder, dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := Write(home, "/opt/forma"); err != nil {
			t.Fatal(err)
		}
		for dir, goes := range map[string]bool{"build": c.goes, "build-unit": true, "kept": false, "extract": false} {
			if _, err := os.Stat(filepath.Join(folder, dir)); os.IsNotExist(err) != goes {
				t.Errorf("%s: %s: %v", c.name, dir, err)
			}
		}
	}
}

// A written manifest, as far as these tests read it.
type writtenManifest struct {
	Version  uint64   `json:"version"`
	Entry    string   `json:"entry"`
	Children []string `json:"children"`
	Steps    []struct {
		ID     string `json:"id"`
		Bundle string `json:"bundle"`
	} `json:"steps"`
}

// Every written workflow's version is the hash of what its folder holds, and
// extract names the version of the draft it starts, in its script and in its
// manifest, so that another draft makes another extract.
func TestEveryWrittenVersionIsItsHash(t *testing.T) {
	home := t.TempDir()
	read := func() (Folder, map[string]writtenManifest) {
		t.Helper()
		folder, err := Write(home, "/opt/forma")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]writtenManifest{}
		for _, w := range folder.Workflows {
			dir := filepath.Join(folder.Path, strings.TrimPrefix(w.Name, Prefix+"/"))
			data, err := os.ReadFile(filepath.Join(dir, "bundle.json"))
			if err != nil {
				t.Fatal(err)
			}
			var m writtenManifest
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(w.Name, err)
			}
			script, err := os.ReadFile(filepath.Join(dir, m.Entry))
			if err != nil {
				t.Fatal(err)
			}
			source := strings.Replace(string(data), `"version": `+strconv.FormatUint(m.Version, 10)+`,`, `"version": 1,`, 1)
			if want := versionOf([]byte(source), script); m.Version != w.Version || m.Version != want {
				t.Errorf("%s: version %d in the manifest, %d in the folder, %d by hash", w.Name, m.Version, w.Version, want)
			}
			out[w.Name] = m
		}
		return folder, out
	}
	first, manifests := read()
	named := draft + "@" + strconv.FormatUint(manifests[draft].Version, 10)
	extract := manifests[Extract]
	if !slices.Equal(extract.Children, []string{named}) {
		t.Error("extract's children are", extract.Children, "and not", named)
	}
	bundles := 0
	for _, step := range extract.Steps {
		if step.Bundle != "" {
			bundles++
			if step.Bundle != named {
				t.Error("step", step.ID, "names", step.Bundle, "and not", named)
			}
		}
	}
	if bundles == 0 {
		t.Error("no step of extract names the draft")
	}
	script, err := os.ReadFile(filepath.Join(first.Path, "extract", "extract.lua"))
	if err != nil || !strings.Contains(string(script), `"`+named+`"`) {
		t.Error(err, "extract's script does not start", named)
	}

	defer func(was []byte) { draftScript = was }(draftScript)
	draftScript = append(bytes.Clone(draftScript), '\n')
	second, _ := read()
	for i := range second.Workflows {
		if second.Workflows[i].Version == first.Workflows[i].Version {
			t.Error(second.Workflows[i].Name, "kept its version after the draft changed")
		}
	}
}

// A replacement that finds nothing would leave every release under one version,
// or a parent that names a child which is not installed. Neither is silent.
func TestWriteFailsWhenThereIsNothingToReplace(t *testing.T) {
	for _, c := range []struct {
		name     string
		manifest *[]byte
		old, new string
		says     string
	}{
		{"extract at version 2", &extractBundle, `"version": 1,`, `"version": 2,`, `extract's manifest does not say "version": 1`},
		{"draft at version 2", &draftBundle, `"version": 1,`, `"version": 2,`, `extract-draft's manifest does not say "version": 1`},
		{"no draft named", &extractBundle, `"forma/extract-draft@1"`, `"forma/other@1"`, "extract's manifest does not name forma/extract-draft@1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			was := *c.manifest
			defer func() { *c.manifest = was }()
			if !bytes.Contains(was, []byte(c.old)) {
				t.Fatal("the manifest does not hold", c.old)
			}
			*c.manifest = bytes.ReplaceAll(was, []byte(c.old), []byte(c.new))
			if _, err := Write(t.TempDir(), "/opt/forma"); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Error(err)
			}
		})
	}
}
