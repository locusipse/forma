// Package project finds a Forma project's sources on disk and loads them.
//
// A system's folder holds intent/, its map files, and targets/, one file
// for each target profile. A project of several systems has an atlas.kdl
// at its root, and each system lives in the folder the atlas names.
package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/validate"
)

// System is one system's sources.
type System struct {
	Dir         string // the system's folder, or "" when given by flags
	MapFiles    []string
	TargetFiles []string
	Map         *intent.Map
	Targets     []*intent.Target
	// Others holds the maps of the project's other systems, by name, once
	// loaded: what a call into another system resolves against.
	Others map[string]*intent.Map
}

// Project is everything one command reads.
type Project struct {
	Root    string
	Atlas   *intent.Atlas
	Systems []*System

	atlasFile string
	focus     string // the system folder asked for, with --atlas
}

// Args are the places a command was pointed at.
type Args struct {
	Dir     string   // a system folder, a project root or a map folder
	MapDir  string   // --map
	Targets []string // --target
	Atlas   string   // --atlas
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// Find resolves the arguments to the files of each system, without
// reading them.
func Find(a Args) (*Project, error) {
	p := &Project{}
	if a.MapDir != "" {
		files, err := intent.KDLFiles(a.MapDir)
		if err != nil {
			return nil, err
		}
		p.Systems = []*System{{MapFiles: files, TargetFiles: a.Targets}}
		p.Root = a.MapDir
		if a.Atlas != "" {
			return p, p.findAtlas(a.Atlas, false)
		}
		return p, nil
	}
	dir := a.Dir
	if dir == "" {
		dir = "."
	}
	p.Root = dir
	atlas := a.Atlas
	if atlas == "" && exists(filepath.Join(dir, "atlas.kdl")) {
		atlas = filepath.Join(dir, "atlas.kdl")
	} else if atlas != "" && a.Dir != "" {
		p.focus = a.Dir // one system of the atlas, read with the others
	}
	if atlas != "" {
		return p, p.findAtlas(atlas, true)
	}
	s, err := findSystem(dir, a.Targets)
	if err != nil {
		return nil, err
	}
	p.Systems = []*System{s}
	return p, nil
}

func findSystem(dir string, targets []string) (*System, error) {
	s := &System{Dir: dir}
	mapDir := filepath.Join(dir, "intent")
	if !exists(mapDir) {
		mapDir = dir
		s.Dir = ""
	}
	files, err := intent.KDLFiles(mapDir)
	if err != nil {
		return nil, err
	}
	s.MapFiles = files
	if len(targets) > 0 {
		s.TargetFiles = targets
	} else if s.Dir != "" && exists(filepath.Join(dir, "targets")) {
		if s.TargetFiles, err = intent.KDLFiles(filepath.Join(dir, "targets")); err != nil {
			return nil, err
		}
	}
	if len(s.MapFiles) == 0 {
		return nil, fmt.Errorf("no intent map in %s: expected .kdl files in %s", dir, mapDir)
	}
	return s, nil
}

// findAtlas records the atlas path; Load reads it. With systems, each
// system the atlas lists is found in its folder.
func (p *Project) findAtlas(path string, systems bool) error {
	a, _, err := intent.LoadAtlas(path)
	if err != nil {
		return err
	}
	p.Atlas = a
	p.atlasFile = path
	if !systems || a == nil {
		return nil
	}
	root := filepath.Dir(path)
	p.Root = root
	for _, s := range a.Systems {
		dir := filepath.Join(root, s.At)
		if !exists(filepath.Join(dir, "intent")) {
			continue // validation reports it
		}
		sys, err := findSystem(dir, nil)
		if err != nil {
			return err
		}
		p.Systems = append(p.Systems, sys)
	}
	return nil
}

// One returns the single system a command works on: the only one, or,
// with --atlas and a folder, the system in that folder.
func (p *Project) One() (*System, error) {
	if len(p.Systems) == 1 {
		return p.Systems[0], nil
	}
	if p.focus != "" {
		want, _ := filepath.Abs(p.focus)
		for _, s := range p.Systems {
			if got, _ := filepath.Abs(s.Dir); s.Dir != "" && got == want {
				return s, nil
			}
		}
		return nil, fmt.Errorf("%s is not the folder of a system the atlas lists", p.focus)
	}
	return nil, fmt.Errorf("this command works on one system; give its folder, with --atlas to read the systems it requires")
}

// Load reads every file and validates each system. It returns the
// problems found, syntax and vocabulary errors included.
func (p *Project) Load() ([]intent.Problem, error) {
	var problems []intent.Problem
	if p.atlasFile != "" {
		a, ps, err := intent.LoadAtlas(p.atlasFile)
		if err != nil {
			return nil, err
		}
		p.Atlas = a
		problems = append(problems, ps...)
	}
	others := map[string]*intent.Map{}
	for _, s := range p.Systems {
		m, ps, err := intent.LoadMap(s.MapFiles)
		if err != nil {
			return nil, err
		}
		s.Map = m
		problems = append(problems, ps...)
		s.Targets = nil
		for _, tf := range s.TargetFiles {
			t, ps, err := intent.LoadTarget(tf)
			if err != nil {
				return nil, err
			}
			problems = append(problems, ps...)
			if t != nil {
				s.Targets = append(s.Targets, t)
			}
		}
		if m.System != nil {
			others[m.System.Name] = m
		}
	}
	if p.Atlas != nil {
		for _, as := range p.Atlas.Systems {
			if _, ok := others[as.Name]; !ok && p.atlasFile != "" {
				dir := filepath.Join(filepath.Dir(p.atlasFile), as.At)
				if !exists(filepath.Join(dir, "intent")) {
					problems = append(problems, intent.Problem{Loc: as.Loc, Severity: intent.Error,
						Code: "missing-system", Msg: fmt.Sprintf("system %q has no intent map in %s", as.Name, filepath.Join(dir, "intent"))})
				}
			}
		}
	}
	for _, s := range p.Systems {
		s.Others = map[string]*intent.Map{}
		for name, m := range others {
			if s.Map == nil || s.Map.System == nil || name != s.Map.System.Name {
				s.Others[name] = m
			}
		}
		if s.Map == nil {
			continue
		}
		src := validate.Sources{Map: s.Map, Targets: s.Targets, Atlas: p.Atlas, Others: others}
		problems = append(problems, validate.Check(src)...)
	}
	// The atlas's own checks run once for each system: keep one of each.
	problems = dedupe(problems)
	validate.Sort(problems)
	return problems, nil
}

func dedupe(ps []intent.Problem) []intent.Problem {
	seen := map[string]bool{}
	var out []intent.Problem
	for _, p := range ps {
		k := p.String()
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

// Target returns the system's target with the given name or file.
func (s *System) Target(name string) *intent.Target {
	for _, t := range s.Targets {
		if t.Name == name || t.File == name {
			return t
		}
	}
	return nil
}

// Parked lists every parked feature, in the map and in each target.
func (s *System) Parked() []*intent.Feature {
	var out []*intent.Feature
	if s.Map != nil {
		for _, f := range s.Map.Features {
			if f.Parked {
				out = append(out, f)
			}
		}
	}
	for _, t := range s.Targets {
		for _, f := range t.Features {
			if f.Parked {
				out = append(out, f)
			}
		}
	}
	return out
}

// Files lists every source file of the project.
func (p *Project) Files() []string {
	var out []string
	if p.atlasFile != "" {
		out = append(out, p.atlasFile)
	}
	for _, s := range p.Systems {
		out = append(out, s.MapFiles...)
		out = append(out, s.TargetFiles...)
	}
	return out
}
