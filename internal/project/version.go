package project

import (
	"fmt"
	"slices"
)

// An ItemChange is one exposed item that differs between two commits.
type ItemChange struct {
	What string // "added", "changed" or "removed"
	Item Item   // as it is now; as it was when removed
}

// A VersionReport is a project's version and what Forma proposes after it, both
// read from commits.
type VersionReport struct {
	Project     Project
	Current     string // "" while the project has none
	Since       string // the commit that set Current
	Changes     []ItemChange
	Proposed    string // "" when nothing changed
	Uncommitted bool   // the graph has changes that are not counted
	// The history is shallow and lacks the commit that set Current, so
	// nothing is compared or proposed.
	Unknown bool
}

// VersionReport reads what changed since the version of the project with the
// ID or name ref was set. It changes nothing.
func (h Home) VersionReport(ref string) (VersionReport, error) {
	found, err := h.Get(ref)
	if err != nil {
		return VersionReport{}, err
	}
	p := &Provider{Project: found}
	r := VersionReport{Project: found}
	head, err := p.Head()
	if err != nil {
		return r, err
	}
	if r.Current, err = p.version(head); err != nil {
		return r, err
	}
	if r.Uncommitted, err = p.Uncommitted(); err != nil {
		return r, err
	}
	now, err := p.At(head)
	if err != nil {
		return r, err
	}
	if r.Current == "" {
		for _, i := range now.Items {
			r.Changes = append(r.Changes, ItemChange{"added", i})
		}
		r.Proposed = firstVersion.String()
		return r, nil
	}
	if r.Since, err = p.versionSetAt(r.Current); err != nil {
		return r, err
	}
	if cut, err := p.shallowAt(r.Since); err != nil || cut {
		r.Since, r.Unknown = "", cut
		return r, err
	}
	then, err := p.At(r.Since)
	if err != nil {
		return r, err
	}
	r.Changes = changes(then.Items, now.Items)
	differs, err := p.git("diff", "--name-only", r.Since, head, "--", GraphDir)
	if err != nil {
		return r, err
	}
	current, err := ParseSemver(r.Current)
	if err != nil {
		return r, err
	}
	if next, ok := propose(current, r.Changes, differs != ""); ok {
		r.Proposed = next.String()
	}
	return r, nil
}

// changes pairs the items by ID, and the rest by node and names, so that an
// item that is only given an ID has not changed.
func changes(then, now []Item) []ItemChange {
	then = slices.Clone(then)
	paired := make([]*Item, len(now))
	pair := func(same func(a, b Item) bool) {
		for i, n := range now {
			if paired[i] != nil {
				continue
			}
			if j := slices.IndexFunc(then, func(o Item) bool { return same(o, n) }); j >= 0 {
				old := then[j]
				paired[i] = &old
				then = slices.Delete(then, j, j+1)
			}
		}
	}
	pair(func(a, b Item) bool { return a.ID != "" && a.ID == b.ID })
	// Two different IDs are two different items.
	unnamed := func(a, b Item) bool { return (a.ID == "" || b.ID == "") && a.node == b.node }
	pair(func(a, b Item) bool { return unnamed(a, b) && a.Same(b) })
	pair(func(a, b Item) bool { return unnamed(a, b) && slices.Equal(sorted(a.Names), sorted(b.Names)) })
	var out []ItemChange
	for i, n := range now {
		switch {
		case paired[i] == nil:
			out = append(out, ItemChange{"added", n})
		case !paired[i].Same(n):
			out = append(out, ItemChange{"changed", n})
		}
	}
	for _, o := range then {
		out = append(out, ItemChange{"removed", o})
	}
	return out
}

// propose is the next version: a removed or changed item breaks, an added one
// extends, and before 1.0.0 each moves the number one place down.
func propose(v Semver, changed []ItemChange, graphDiffers bool) (Semver, bool) {
	breaks := slices.ContainsFunc(changed, func(c ItemChange) bool { return c.What != "added" })
	major := Semver{v.Major + 1, 0, 0}
	minor := Semver{v.Major, v.Minor + 1, 0}
	patch := Semver{v.Major, v.Minor, v.Patch + 1}
	if v.Major == 0 {
		major, minor = minor, patch
	}
	switch {
	case breaks:
		return major, true
	case len(changed) > 0:
		return minor, true
	case graphDiffers:
		return patch, true
	}
	return v, false
}

// SetVersion writes the version a person chose to the project with the ID or
// name ref, as one commit of the manifest. It must be higher than the current.
func (h Home) SetVersion(ref, number string) (Project, error) {
	next, err := ParseSemver(number)
	if err != nil {
		return Project{}, err
	}
	h.Sync()
	// Look before locking, so that a wrong reference creates no home.
	c, err := h.scan()
	if err != nil {
		return Project{}, err
	}
	if _, err := c.get(ref); err != nil {
		return Project{}, err
	}
	unlock, err := h.lock()
	if err != nil {
		return Project{}, err
	}
	defer unlock()
	if c, err = h.scan(); err != nil {
		return Project{}, err
	}
	target, err := c.get(ref)
	if err != nil {
		return Project{}, err
	}
	b, err := h.readBindings()
	if err != nil {
		return Project{}, err
	}
	if current := target.ProjectVersion; current != nil && next.Compare(*current) <= 0 {
		return Project{}, fmt.Errorf("%s is not higher than the version of project %s, %s", next, target.Name, current)
	}
	defer holdSignals()()
	target.ProjectVersion = &next
	if err := target.commitManifest("Set version " + next.String()); err != nil {
		return Project{}, err
	}
	return target.view(b), nil
}
