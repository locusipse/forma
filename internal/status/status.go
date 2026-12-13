// Package status compares a system's generated files with its sources:
// which partitions, units and spec files are out of date.
package status

import (
	"os"
	"path/filepath"
	"sort"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/digest"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
)

// Item is one thing that is out of date, or waiting.
type Item struct {
	Target string `json:"target"`
	Shape  string `json:"shape,omitempty"`
	Unit   string `json:"unit,omitempty"`
	Slot   string `json:"slot,omitempty"`
	File   string `json:"file,omitempty"`
	// Kind: partition-missing, partition-stale, cases-missing, cases-stale,
	// spec-missing, unit-new, unit-stale, unit-removed, prose-pending,
	// file-edited, file-missing.
	Kind string `json:"kind"`
}

// Report is the state of one system.
type Report struct {
	Items []Item `json:"items"`
	// Units maps target to unit to "current", "stale" or "new" (no
	// partition yet, or a projection that lacks the unit), for the viewer.
	Units map[string]map[string]string `json:"units"`
}

// Check builds each target's partition from the sources and compares it,
// and every projection under specs/<target>/, with what is on disk.
func Check(root string, m *intent.Map, targets []*intent.Target) (*Report, error) {
	r := &Report{Items: []Item{}, Units: map[string]map[string]string{}}
	for _, t := range targets {
		units := map[string]string{}
		r.Units[t.Name] = units
		want, err := partition.Build(m, t)
		if err != nil {
			return nil, err
		}
		path := filepath.Join(root, "partition", t.Name+".kdl")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			r.Items = append(r.Items, Item{Target: t.Name, File: path, Kind: "partition-missing"})
			for _, u := range want.Units {
				units[u.Name] = "new"
			}
			continue
		}
		if _, err := want.MergeCases(path); err != nil {
			return nil, err
		}
		on, _, err := partition.Read(path)
		if err != nil {
			return nil, err
		}
		if on == nil || on.Inputs != want.Inputs {
			r.Items = append(r.Items, Item{Target: t.Name, File: path, Kind: "partition-stale"})
		}
		for _, u := range want.Units {
			units[u.Name] = "current"
			switch u.CaseStatus {
			case "missing":
				r.Items = append(r.Items, Item{Target: t.Name, Unit: u.Name, Kind: "cases-missing"})
			case "stale":
				r.Items = append(r.Items, Item{Target: t.Name, Unit: u.Name, Kind: "cases-stale"})
				units[u.Name] = "stale"
			}
		}
		shapes, _ := filepath.Glob(filepath.Join(root, "specs", t.Name, "*", "forma.lock"))
		sort.Strings(shapes)
		for _, lockPath := range shapes {
			r.projection(t.Name, lockPath, want, units)
		}
	}
	return r, nil
}

type lock struct {
	shape     string
	partition string
	units     map[string]string
	prose     map[string][]string // unit -> pending slots
	files     map[string]string
}

func readLock(path string) (*lock, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		return nil, err
	}
	l := &lock{units: map[string]string{}, prose: map[string][]string{}, files: map[string]string{}}
	str := func(n *kdl.Node, k string) string { v, _ := n.Prop(k); return v.Str() }
	for _, root := range kdl.Active(doc.Nodes) {
		l.shape, l.partition = str(root, "shape"), str(root, "partition")
		for _, n := range kdl.Active(root.ChildNodes()) {
			if len(n.Args()) == 0 {
				continue
			}
			name := n.Args()[0].Str()
			switch n.Name {
			case "unit":
				l.units[name] = str(n, "inputs")
				for _, p := range kdl.Active(n.ChildNodes()) {
					if str(p, "status") == "pending" && len(p.Args()) > 0 {
						l.prose[name] = append(l.prose[name], p.Args()[0].Str())
					}
				}
			case "file":
				l.files[name] = str(n, "sha256")
			}
		}
	}
	return l, nil
}

func (r *Report) projection(target, lockPath string, want *partition.Partition, units map[string]string) {
	dir := filepath.Dir(lockPath)
	shape := filepath.Base(dir)
	l, err := readLock(lockPath)
	if err != nil {
		r.Items = append(r.Items, Item{Target: target, Shape: shape, File: lockPath, Kind: "file-edited"})
		return
	}
	grainChange := l.units["change"] != ""
	if grainChange {
		if l.partition != want.Inputs {
			r.Items = append(r.Items, Item{Target: target, Shape: shape, Unit: "change", Kind: "unit-stale"})
		}
	} else {
		seen := map[string]bool{}
		for _, u := range want.Units {
			seen[u.Name] = true
			old, ok := l.units[u.Name]
			switch {
			case !ok:
				r.Items = append(r.Items, Item{Target: target, Shape: shape, Unit: u.Name, Kind: "unit-new"})
				if units[u.Name] != "stale" {
					units[u.Name] = "new"
				}
			case old != want.Digest(u):
				r.Items = append(r.Items, Item{Target: target, Shape: shape, Unit: u.Name, Kind: "unit-stale"})
				units[u.Name] = "stale"
			}
		}
		var gone []string
		for name := range l.units {
			if !seen[name] {
				gone = append(gone, name)
			}
		}
		sort.Strings(gone)
		for _, name := range gone {
			r.Items = append(r.Items, Item{Target: target, Shape: shape, Unit: name, Kind: "unit-removed"})
		}
	}
	var units2 []string
	for u := range l.prose {
		units2 = append(units2, u)
	}
	sort.Strings(units2)
	for _, u := range units2 {
		for _, slot := range l.prose[u] {
			r.Items = append(r.Items, Item{Target: target, Shape: shape, Unit: u, Slot: slot, Kind: "prose-pending"})
		}
	}
	var names []string
	for name := range l.files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			r.Items = append(r.Items, Item{Target: target, Shape: shape, File: filepath.Join(dir, name), Kind: "file-missing"})
			continue
		}
		if digest.Bytes(b) != l.files[name] {
			r.Items = append(r.Items, Item{Target: target, Shape: shape, File: filepath.Join(dir, name), Kind: "file-edited"})
		}
	}
}

// OutOfDate reports whether any item is more than waiting for a model.
func (r *Report) OutOfDate() bool {
	for _, it := range r.Items {
		switch it.Kind {
		case "cases-missing", "prose-pending":
		default:
			return true
		}
	}
	return false
}

// LockFiles lists the files a projection's forma.lock records, relative to
// its folder.
func LockFiles(path string) ([]string, error) {
	l, err := readLock(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for name := range l.files {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}
