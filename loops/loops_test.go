package loops

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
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
	if err != nil || !reflect.DeepEqual(same.Workflows, first.Workflows) {
		t.Fatal(same, err)
	}
	moved, err := Write(home, `/opt/two "quoted"/forma`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range moved.Workflows {
		// Only extract names a path: the drafts, queue and intake are told theirs
		// by each run, so a program that moved asks for no new version of them.
		if changed := moved.Workflows[i].Version != first.Workflows[i].Version; changed != (moved.Workflows[i].Name == Extract) {
			t.Errorf("%s: %v then %v", moved.Workflows[i].Name, first.Workflows[i], moved.Workflows[i])
		}
	}
	script, err := os.ReadFile(filepath.Join(home, FolderName, "extract", "extract.lua"))
	if err != nil || !strings.Contains(string(script), `local FORMA = "/opt/two \"quoted\"/forma"`) {
		t.Fatal(err, "the program's path is not written as a string of Lua")
	}
	// Every mark of a script is filled in.
	scripts, err := filepath.Glob(filepath.Join(home, FolderName, "*", "*.lua"))
	if err != nil || len(scripts) != len(first.Workflows) || len(scripts) != 13 {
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
	parents := map[string][]string{
		Extract: {Prefix + "/extract-draft"},
		Queue:   {Prefix + "/queue-brief", Prefix + "/queue-group"},
		Intake:  {Prefix + "/intake-draft"},
	}
	for parent, children := range parents {
		var named []string
		for _, child := range children {
			named = append(named, child+"@"+strconv.FormatUint(manifests[child].Version, 10))
		}
		if !slices.Equal(manifests[parent].Children, named) {
			t.Error(parent, "has the children", manifests[parent].Children, "and not", named)
		}
		var stepped []string
		for _, step := range manifests[parent].Steps {
			if step.Bundle != "" {
				stepped = append(stepped, step.Bundle)
				if !slices.Contains(named, step.Bundle) {
					t.Error(parent, "step", step.ID, "names", step.Bundle)
				}
			}
		}
		if len(stepped) != len(named) {
			t.Error(parent, "has the steps of the bundles", stepped, "and not of", named)
		}
		script, err := os.ReadFile(filepath.Join(first.Path, strings.TrimPrefix(parent, Prefix+"/"), manifests[parent].Entry))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range named {
			if !strings.Contains(string(script), `"`+name+`"`) {
				t.Error(parent, "has a script that does not start", name)
			}
		}
	}

	// Another child makes another parent, which names it.
	for parent, file := range map[string]string{
		Extract: "extract/draft/draft.lua", Queue: "queue/brief/brief.lua", Intake: "intake/draft/draft.lua",
	} {
		changed(t, file, "\n", "\n-- another\n")
		second, _ := read()
		for i, w := range second.Workflows {
			if w.Name == parent && w.Version == first.Workflows[i].Version {
				t.Error(parent, "kept its version after", file, "changed")
			}
		}
		sources = embedded
	}
}

// changed replaces old with new in one of the workflows' files, until the test
// ends or sources is put back.
func changed(t *testing.T, file, old, new string) {
	t.Helper()
	all := fstest.MapFS{}
	if err := fs.WalkDir(embedded, ".", func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(embedded, at)
		all[at] = &fstest.MapFile{Data: data}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(all[file].Data, []byte(old)) {
		t.Fatal(file, "does not hold", old)
	}
	all[file] = &fstest.MapFile{Data: bytes.ReplaceAll(all[file].Data, []byte(old), []byte(new))}
	sources = all
	t.Cleanup(func() { sources = embedded })
}

// A replacement that finds nothing would leave every release under one version,
// or a parent that names a child which is not installed. Neither is silent.
func TestWriteFailsWhenThereIsNothingToReplace(t *testing.T) {
	for _, c := range []struct {
		name     string
		file     string
		old, new string
		says     string
	}{
		{"extract at version 2", "extract/extract/bundle.json", `"version": 1,`, `"version": 2,`, `extract's manifest does not say "version": 1`},
		{"a draft at version 2", "intake/draft/bundle.json", `"version": 1,`, `"version": 2,`, `intake-draft's manifest does not say "version": 1`},
		{"no draft named", "extract/extract/bundle.json", `"forma/extract-draft@1"`, `"forma/other@1"`, `extract does not name "forma/extract-draft@1"`},
		{"no brief named in the script", "queue/queue/queue.lua", `"forma/queue-brief@1"`, `"forma/other@1"`, `queue does not name "forma/queue-brief@1"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			changed(t, c.file, c.old, c.new)
			if _, err := Write(t.TempDir(), "/opt/forma"); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Error(err)
			}
		})
	}
}

// What installed the folder can check it against what was written: each
// workflow gives every file of its folder with the hash of its bytes.
func TestEveryWorkflowGivesTheHashesOfItsFiles(t *testing.T) {
	folder, err := Write(t.TempDir(), "/opt/forma")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range folder.Workflows {
		dir := filepath.Join(folder.Path, strings.TrimPrefix(w.Name, Prefix+"/"))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var want []File
		for _, e := range entries { // in order of their names
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			want = append(want, File{Path: e.Name(), SHA256: fmt.Sprintf("%x", sha256.Sum256(b))})
		}
		if len(want) != 2 || !slices.Equal(w.Files, want) {
			t.Errorf("%s: %v, want %v", w.Name, w.Files, want)
		}
	}
}

// Centurion keeps what it installs under a version, so a write that stops half
// way must not leave a new version beside an old script.
func TestAWriteThatStopsAtAScriptLeavesTheManifestAsItWas(t *testing.T) {
	home := t.TempDir()
	if _, err := Write(home, "/opt/forma"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, FolderName, "queue")
	before, err := os.ReadFile(filepath.Join(dir, "bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	// A folder where the script is: it cannot be written.
	script := filepath.Join(dir, "queue.lua")
	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(script, 0o755); err != nil {
		t.Fatal(err)
	}
	changed(t, "queue/queue/queue.lua", "\n", "\n-- another\n")
	if _, err := Write(home, "/opt/forma"); err == nil {
		t.Fatal("the write did not stop")
	}
	after, err := os.ReadFile(filepath.Join(dir, "bundle.json"))
	if err != nil || !bytes.Equal(after, before) {
		t.Errorf("the manifest was written before its script: %v", err)
	}
}
