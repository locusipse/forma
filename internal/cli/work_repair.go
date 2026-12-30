package cli

// forma repair: what it reads, checks and applies.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/project"
)

// Card is one broken link with what is needed to repair it.
type repairCardData struct {
	Label   string        `json:"label"` // of the link, for the run's result
	Project workProject   `json:"project"`
	Node    workNode      `json:"node"`
	Other   string        `json:"other_project"`
	OtherN  string        `json:"other_name"`
	Item    string        `json:"item"`
	Names   []string      `json:"item_names"` // as they were when last checked
	Follow  string        `json:"follow"`
	Checked workRecord    `json:"checked"`
	Commit  string        `json:"other_commit"` // of the other project, when read
	Exposed []exposedItem `json:"exposed"`
	Digest  string        `json:"digest"`
}

// Broken is what was found in some projects.
type brokenFound struct {
	Cards []repairCardData `json:"cards"`
	Notes []string         `json:"notes"` // what cannot be repaired now, and why
	Names []string         `json:"names"` // the projects looked at
	Found int              `json:"found"` // broken links, repairable or not
}

// Broken reads the broken links of the projects with the IDs or names refs.
func brokenLinks(h project.Home, refs []string) (brokenFound, error) {
	out := brokenFound{Cards: []repairCardData{}, Notes: []string{}, Names: []string{}}
	for _, ref := range refs {
		r, err := readLinks(ref)
		var p workProject
		if err == nil {
			p, err = workProjectOf(h, r.Project)
		}
		if err != nil {
			if len(refs) == 1 {
				return out, err
			}
			out.Notes = append(out.Notes, fmt.Sprintf("project %s was not read: %s", inQuotes(ref), line(err.Error(), maxText)))
			continue
		}
		out.Names = append(out.Names, line(p.Name, maxName))
		dirty := clean(p)
		for _, l := range r.Links {
			switch l.State {
			case stateUnresolved:
				out.Notes = append(out.Notes, fmt.Sprintf("a link of %s in %s cannot be read: %s", inQuotes(l.NodeName), inQuotes(p.Name), line(l.Problem, maxText)))
			case stateBroken:
				out.Found++
				switch {
				case dirty != nil:
					out.Notes = append(out.Notes, dirty.Error())
				case l.Uncommitted:
					out.Notes = append(out.Notes, fmt.Sprintf("project %s has changes that are not committed: commit them there before the link of %s in %s is repaired", inQuotes(l.OtherN), inQuotes(l.NodeName), inQuotes(p.Name)))
				default:
					card, err := repairCard(h, p, l)
					if err != nil {
						out.Notes = append(out.Notes, fmt.Sprintf("the link of %s in %s cannot be repaired now: %s", inQuotes(l.NodeName), inQuotes(p.Name), line(err.Error(), maxText)))
						continue
					}
					out.Cards = append(out.Cards, card)
				}
			}
		}
	}
	out.Notes = slices.Compact(out.Notes)
	return out, nil
}

func repairCard(h project.Home, p workProject, l workLink) (repairCardData, error) {
	c := repairCardData{Project: p, Other: l.Other, OtherN: l.OtherN, Item: l.Item, Names: l.Names, Follow: l.Follow, Checked: l.Checked}
	if c.Names == nil {
		c.Names = []string{}
	}
	other, err := workProjectOf(h, l.Other)
	if err != nil {
		return c, err
	}
	// Read before what is exposed, so that a later commit is never taken for
	// the one that was shown.
	if c.Commit, err = head(other.Folder); err != nil {
		return c, err
	}
	// A name that is not shown as it is cannot be proposed.
	if c.Exposed, err = exposedBy(other.Folder, fits); err != nil {
		return c, err
	}
	if c.Node, err = requiringNode(p.Folder, l.Node); err != nil {
		return c, err
	}
	c.Label = inQuotes(c.Node.Name) + " to " + c.name() + " in " + inQuotes(p.Name)
	c.Digest = digest(c)
	return c, nil
}

// Proposal names a broken link and what should replace its item: no name when
// nothing does.
type repairProposal struct {
	Project string   `json:"project"`
	Node    string   `json:"node"`
	Other   string   `json:"other_project"`
	Item    string   `json:"item"`
	Digest  string   `json:"digest"`
	Names   []string `json:"items"`
	Why     string   `json:"why"`
	Commit  string   `json:"commit"` // of the other project, as it was read
}

// A workChecked is a proposal that may be shown, or why it may not.
type workChecked struct {
	OK      bool   `json:"ok"`
	Refused string `json:"refused"`
	Summary string `json:"summary"` // what the person approves
	// Stale means a project changed, so no other proposal would be taken.
	Stale bool `json:"stale"`
}

// A workApplied says whether a proposal was applied.
type workApplied struct {
	Applied bool   `json:"applied"`
	Why     string `json:"why"`
	Note    string `json:"note"` // of an earlier change that was put back first
}

const (
	maxNames     = 8
	maxSummary   = 15000 // a question holds 16 KiB
	changedSince = "a project changed since this was read, so nothing was changed; run the command again"
)

// find reads the card of the proposal's link. found is false when the link is
// not broken any more.
func findCard(h project.Home, x repairProposal) (repairCardData, bool, error) {
	b, err := brokenLinks(h, []string{x.Project})
	if err != nil {
		return repairCardData{}, false, err
	}
	for _, c := range b.Cards {
		if c.Node.ID == x.Node && c.Other == x.Other && c.Item == x.Item {
			return c, true, nil
		}
	}
	return repairCardData{}, false, nil
}

func (c repairCardData) exposes(name string) (exposedItem, bool) {
	i := slices.IndexFunc(c.Exposed, func(e exposedItem) bool { return e.Name == name })
	if i < 0 {
		return exposedItem{}, false
	}
	return c.Exposed[i], true
}

// check is what code says of a proposal before a person sees it.
func (c repairCardData) check(x repairProposal) workChecked {
	if len(x.Names) > maxNames {
		return workChecked{Refused: fmt.Sprintf("it names %d items, and %d is the most", len(x.Names), maxNames)}
	}
	for i, name := range x.Names {
		if _, ok := c.exposes(name); !ok {
			return workChecked{Refused: fmt.Sprintf("%s does not expose %q now", inQuotes(c.OtherN), line(name, 80))}
		}
		if slices.Contains(x.Names[:i], name) {
			return workChecked{Refused: fmt.Sprintf("it names %s twice", inQuotes(name))}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Repair a broken link of project %s.\n\n", inQuotes(c.Project.Name))
	fmt.Fprintf(&b, "Old: %s requires %s of project %s, checked at %s. %s no longer exposes it.\n\n", inQuotes(c.Node.Name), c.name(), inQuotes(c.OtherN), line(c.Checked.String(), maxName), inQuotes(c.OtherN))
	if len(x.Names) == 0 {
		b.WriteString("Proposed: nothing replaces it, so the link is removed.\n")
	} else {
		fmt.Fprintf(&b, "Proposed, as %s is at commit %s:\n", inQuotes(c.OtherN), shortCommit(c.Commit))
		for _, name := range x.Names {
			e, _ := c.exposes(name)
			fmt.Fprintf(&b, "  %s (%s): %s\n", inQuotes(e.Name), inQuotes(e.Node), line(strings.Join(append(slices.Clone(e.Promises), e.Budgets...), "; "), maxText))
		}
		fmt.Fprintf(&b, "  %s\n", unshown)
	}
	fmt.Fprintf(&b, "\nWhy, in the model's words: %s\n", line(x.Why, 2000))
	fmt.Fprintf(&b, "\nWhat will change, in %s only:\n", c.Project.Folder)
	for _, name := range x.Names {
		fmt.Fprintf(&b, "  - a link from %s to %s of %s is added (%s)\n", inQuotes(c.Node.Name), inQuotes(name), inQuotes(c.OtherN), c.Follow)
	}
	fmt.Fprintf(&b, "  - the link to %s is removed\n", c.name())
	b.WriteString("All of it is one change set, accepted and committed once.\n")
	b.WriteString("\nApproving does this. Rejecting changes nothing; a reason asks for another proposal.")
	summary, fits := toShow(b.String())
	if !fits {
		return workChecked{Refused: "it is too long to show whole"}
	}
	return workChecked{OK: true, Summary: summary}
}

func (c repairCardData) name() string { return named(c.Names, c.Item) }

// repairCheck says whether a proposal may be shown.
func repairCheck(h project.Home, x repairProposal) (workChecked, error) {
	c, found, err := findCard(h, x)
	switch {
	case err != nil:
		return workChecked{}, err
	case !found || c.Digest != x.Digest:
		return workChecked{Refused: changedSince, Stale: true}, nil
	}
	return c.check(x), nil
}

// repairApply applies an approved proposal with link replace: the new links and
// the old one's removal are one change, made whole or not at all. The same
// proposal asked again is answered as applied.
func repairApply(h project.Home, x repairProposal) (workApplied, error) {
	c, found, err := findCard(h, x)
	switch {
	case err != nil:
		return workApplied{Why: "nothing was changed: " + line(err.Error(), 2000)}, nil
	case found && c.Digest != x.Digest:
		return workApplied{Why: changedSince}, nil
	case found:
		if v := c.check(x); !v.OK {
			return workApplied{Why: v.Refused}, nil
		}
	}
	// A link that is not there any more is looked for in what was done before.
	args := []string{"link", "replace", "--project", x.Project}
	if x.Commit != "" {
		args = append(args, "--at", x.Commit)
	}
	args = append(append(args, x.Node, x.Other, x.Item), x.Names...)
	if _, err := selfRun(nil, args...); err != nil {
		if !found {
			return workApplied{Why: changedSince}, nil
		}
		return workApplied{Why: "nothing was changed: " + line(err.Error(), 2000)}, nil
	}
	return workApplied{Applied: true}, nil
}
