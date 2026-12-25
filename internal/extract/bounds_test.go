package extract

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/project"
)

// A name in the code cannot write lines of its own into what a person reads.
func TestLeftOutQuotesAndBoundsTheNamesOfFolders(t *testing.T) {
	files := map[string]string{
		"x.\nNothing else was left out.\n+ audit (system): approved/vendor/a": "a\n",
		"a\u202eb/vendor/a":  "a\n",
		"a\x1b[2Jb/vendor/a": "a\n",
		"new\u2028line.go":   "package a\n",
		"seen\u200bnot.go":   "package a\n",
		"kept/code.go":       "package kept\n",
	}
	long := strings.Repeat("y", 200)
	for i := range 20 {
		files[fmt.Sprintf("%02d%s/%s/%s/vendor/a", i, long, long, long)] = "a\n"
	}
	f, err := Read([]project.Repository{repository(t, "odd", files)})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, line := range f.LeftOut {
		total += len(line)
		if len(line) > 200 || strings.ContainsFunc(line, func(r rune) bool { return !unicode.IsGraphic(r) }) {
			t.Errorf("left out as %d bytes: %q", len(line), line)
		}
	}
	if len(f.LeftOut) > 8 || total > 1500 {
		t.Errorf("%d lines, %d bytes: %q", len(f.LeftOut), total, f.LeftOut)
	}
	if !slices.ContainsFunc(f.LeftOut, func(l string) bool { return strings.Contains(l, "more folders that are not read") }) {
		t.Errorf("the other folders are not counted: %q", f.LeftOut)
	}
	if f.Repository("odd").Files != 1 {
		t.Errorf("%d files are read", f.Repository("odd").Files)
	}
}

func TestViewKeepsManyPackagesAndRepositoriesInItsBudget(t *testing.T) {
	files := map[string]string{}
	for i := range 100 {
		files[fmt.Sprintf("packages/p%03d/package.json", i)] = fmt.Sprintf(`{"name": "@shop/p%03d", "main": "index.js"}`, i)
		files[fmt.Sprintf("packages/p%03d/index.js", i)] = "export const a = 1\n"
	}
	one := repository(t, "many", files)
	var repositories []project.Repository
	for i := range 6 {
		r := one
		r.Name = fmt.Sprintf("many%d", i)
		repositories = append(repositories, r)
	}
	for _, list := range [][]project.Repository{{one}, repositories} {
		f, err := Read(list)
		if err != nil {
			t.Fatal(err)
		}
		for _, budget := range []int{8000, 20000, 60000} {
			view := f.View(nil, budget)
			b, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			if len(b) > budget {
				t.Errorf("%d repositories: %d bytes in a budget of %d", len(list), len(b), budget)
			}
			if budget == 8000 && !strings.Contains(strings.Join(view.LeftOut, "\n"), "packages") {
				t.Errorf("the cut of packages is not said: %q", view.LeftOut)
			}
		}
	}
}

func TestACircleOfRequirementsIsNamed(t *testing.T) {
	f, err := Read([]project.Repository{repository(t, "app", map[string]string{
		"go.mod":            "module example.test/app\n",
		"api/api.go":        "package api\n\nimport _ \"example.test/app/core\"\n",
		"api/types/t.go":    "package types\n",
		"core/core.go":      "package core\n",
		"core/sub/store.go": "package sub\n\nimport _ \"example.test/app/api/types\"\n",
		"cli/main.go":       "package main\n\nimport _ \"example.test/app/api\"\n\nfunc main() {}\n",
	})})
	if err != nil {
		t.Fatal(err)
	}
	node := func(name, path string) ReplyNode {
		return ReplyNode{Name: name, Kind: "system", Intent: "Does " + name + ".", Code: []Place{{"app", path}}}
	}
	plan, why := Check(&arch.Graph{}, f, Step{Name: Atlas}, Reply{Nodes: []ReplyNode{node("api", "api"), node("core", "core"), node("cli", "cli")}})
	if why != "" {
		t.Fatal(why)
	}
	const says = "api, core need each other in a circle"
	if !strings.Contains(plan.Summary, says) || !strings.Contains(strings.Join(plan.Notes, "\n"), says) {
		t.Errorf("the circle is not named:\n%s\n%q", plan.Summary, plan.Notes)
	}
}
