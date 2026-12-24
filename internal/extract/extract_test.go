package extract

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
)

// repository commits the files as one repository and returns it.
func repository(t *testing.T, name string, files map[string]string) project.Repository {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	dir := filepath.Join(t.TempDir(), name)
	for file, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=T", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git: %v: %s", err, out)
		}
	}
	return project.Repository{Name: name, Path: dir}
}

func TestReadStatesWhatBuildFilesAndImportsDo(t *testing.T) {
	lib := repository(t, "lib", map[string]string{
		"package.json":  `{"name": "@shop/lib", "main": "src/index.ts"}`,
		"src/index.ts":  "export const price = 1\n",
		"tests/a.ts":    "import { price } from '../src/index'\n",
		"vendor/x/y.go": "package y\n",
	})
	app := repository(t, "app", map[string]string{
		"package.json":   `{"name": "app", "dependencies": {"@shop/lib": "1"}, "bin": {"app": "cli.js"}}`,
		"cli.js":         "require('./web/page')\n",
		"web/page.js":    "export function page() {}\n",
		"go.mod":         "module example.test/app\n\nrequire (\n\texample.test/other v1.0.0 // indirect\n)\n",
		"cmd/main.go":    "package main\n\nimport \"example.test/app/store\"\n\nfunc main() { store.Open() }\n",
		"store/store.go": "package store\n\n// Open opens.\nfunc Open() {}\n",
	})
	// What is not committed is not read.
	if err := os.WriteFile(filepath.Join(app.Path, "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Read([]project.Repository{app, lib, {Name: "gone"}})
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, d := range f.Dependencies {
		said = append(said, d.From.String()+" > "+d.To.String())
	}
	want := []string{"app:. > app:web", "app:. > lib:.", "app:cmd > app:store", "lib:tests > lib:src"}
	if !reflect.DeepEqual(said, want) {
		t.Errorf("dependencies %q, want %q", said, want)
	}
	a := f.Repository("app")
	if a.Uncommitted != 1 || f.Has(Place{"app", "secret.txt"}) || !f.Has(Place{"app", "store"}) {
		t.Errorf("app: %d uncommitted", a.Uncommitted)
	}
	if want := []string{"cli.js", "cmd/main.go"}; !reflect.DeepEqual(a.Entries, want) {
		t.Errorf("entry points %q, want %q", a.Entries, want)
	}
	if got := a.dirs["store"].Surface; !strings.Contains(got, "func Open") {
		t.Errorf("surface %q", got)
	}
	if f.Repository("lib").Tests != 1 || f.Has(Place{"lib", "vendor/x/y.go"}) {
		t.Errorf("lib: %+v", f.Repository("lib"))
	}
	for _, left := range []string{"repository gone: it is not on this machine", `repository lib: 1 files in "vendor"`} {
		if !slices.Contains(f.LeftOut, left) {
			t.Errorf("left out %q, without %q", f.LeftOut, left)
		}
	}
}

func TestViewKeepsToItsBudgetAndSaysWhatItLeftOut(t *testing.T) {
	files := map[string]string{"README.md": strings.Repeat("words ", 1000)}
	for _, a := range strings.Fields("a b c d e f g h") {
		for _, b := range strings.Fields("i j k l m n o p") {
			files[a+"/deep/"+b+"/code.go"] = "package " + b + "\n\n// X is.\nfunc X" + strings.Repeat("y", 200) + "() {}\n"
		}
	}
	f, err := Read([]project.Repository{repository(t, "big", files)})
	if err != nil {
		t.Fatal(err)
	}
	for _, budget := range []int{150000, 3000} {
		view := f.View(nil, budget)
		if len(view.LeftOut) == 0 {
			t.Fatalf("budget %d: nothing is said to be left out", budget)
		}
	}
	small := f.View(nil, 3000)
	if n := len(small.Repositories[0].Dirs); n != 17 || !slices.Contains(small.LeftOut, "left out to fit the model's turn: folders more than 2 deep") {
		t.Errorf("%d folders, left out %q", n, small.LeftOut)
	}
	if scoped := f.View([]Place{{"big", "a"}}, 150000); len(scoped.Repositories[0].Dirs) != 10 {
		t.Errorf("the scope holds %d folders", len(scoped.Repositories[0].Dirs))
	}
}

func TestFromIsReadAsItIsWritten(t *testing.T) {
	places := []Place{{"a", ""}, {"a", "cmd/x"}, {"b", "one file.go"}}
	rev := strings.Repeat("a1", 20)
	from := From(places, map[string]string{"a": rev, "b": rev})
	if want := "a:., cmd/x @ " + rev + "; b:one file.go @ " + rev; from != want {
		t.Fatalf("from %q", from)
	}
	if got := ParseFrom(from); !reflect.DeepEqual(got, places) {
		t.Errorf("places %v", got)
	}
	if got := ParseFrom("lookup.Find @ 4c1e9b2"); got != nil {
		t.Errorf("another from gives %v", got)
	}
}
