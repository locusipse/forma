package cli

// forma catch-up: what it reads, checks and applies.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/project"
)

// The keys of a manifest a change set of a catch-up may write. A link, an
// exposed item and what a node owns are not among them.
var editable = []string{"intent", "invariants", "accept"}

// Move is one pinned link that is behind.
type Move struct {
	Node     string          `json:"node"`
	NodeName string          `json:"node_name"`
	Other    string          `json:"other_project"`
	OtherN   string          `json:"other_name"`
	Item     string          `json:"item"`
	Names    []string        `json:"item_names"`
	From     string          `json:"from"`
	To       string          `json:"to"`
	Commit   string          `json:"other_commit"` // of the other project, which the record moves to
	Versions []VersionChange `json:"versions"`
	// Touched is true when the item is not what it was when last checked.
	Touched bool          `json:"touched"`
	Now     []exposedItem `json:"now"` // the item as it is exposed now
}

// VersionChange is one version walked.
type VersionChange struct {
	Version string `json:"version"`
	Changes string `json:"changes"` // yes, no or unknown
}

// UsedBy is a node whose link is touched, with the parts a change set may
// write.
type UsedBy struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Manifest string `json:"manifest"`
	Text     string `json:"text"`
}

// Behind is what a project has to catch up with.
type behindProject struct {
	Label   string      `json:"label"` // the project's name, for the run's result
	Project workProject `json:"project"`
	Links   []Move      `json:"links"`
	Nodes   []UsedBy    `json:"nodes"` // of the touched links
	Notes   []string    `json:"notes"`
	// Stuck counts the pinned links that cannot be brought forward now:
	// behind or not readable.
	Stuck  int    `json:"stuck"`
	Digest string `json:"digest"`
	// Graph is the hash of the graph as it was read.
	Graph string `json:"graph"`
}

// touched reports whether a change reaches something the project uses.
func (b behindProject) touched() bool { return len(b.Nodes) > 0 }

// Behind reads the pinned links of the project that are behind.
func behindLinks(h project.Home, ref string) (behindProject, error) {
	out := behindProject{Links: []Move{}, Nodes: []UsedBy{}, Notes: []string{}}
	r, err := readLinks(ref)
	if err != nil {
		return out, err
	}
	if out.Project, err = workProjectOf(h, r.Project); err != nil {
		return out, err
	}
	out.Label = inQuotes(out.Project.Name)
	exposed := map[string][]exposedItem{}
	commits := map[string]string{}
	var used []string
	for _, l := range r.Links {
		behind := l.State == stateChanged || l.Behind != nil && *l.Behind > 0
		if l.Follow != "latest" && (l.State == stateBroken || l.State == stateUnresolved) {
			out.Stuck++
		}
		switch {
		case l.State == stateBroken:
			out.Notes = append(out.Notes, fmt.Sprintf("a link of %s points at nothing: 'forma repair' repairs it", inQuotes(l.NodeName)))
			continue
		case l.State == stateUnresolved:
			out.Notes = append(out.Notes, fmt.Sprintf("a link of %s cannot be read: %s", inQuotes(l.NodeName), line(l.Problem, maxText)))
			continue
		case l.Follow != "pinned" || !behind:
			continue
		case l.Uncommitted:
			out.Notes = append(out.Notes, fmt.Sprintf("project %s has changes that are not committed: commit them there before %s catches up with it", inQuotes(l.OtherN), inQuotes(l.NodeName)))
			out.Stuck++
			continue
		}
		m := Move{Node: l.Node, NodeName: l.NodeName, Other: l.Other, OtherN: l.OtherN, Item: l.Item, Names: l.Names,
			From: l.Checked.String(), To: "the latest commit", Versions: []VersionChange{},
			Touched: l.State == stateChanged, Now: []exposedItem{}}
		if m.Names == nil {
			m.Names = []string{}
		}
		for _, v := range l.Versions {
			changes := "unknown"
			if v.Changes != nil {
				changes = map[bool]string{true: "yes", false: "no"}[*v.Changes]
			}
			m.Versions = append(m.Versions, VersionChange{v.Version, changes})
			m.To = "version " + v.Version
		}
		items, read := exposed[l.Other]
		if !read {
			other, err := workProjectOf(h, l.Other)
			if err == nil {
				// Before what is exposed, as for a repair.
				commits[l.Other], err = head(other.Folder)
			}
			if err == nil {
				// Only the items the links name are shown, quoted.
				items, err = exposedBy(other.Folder, func(string) bool { return true })
			}
			if err != nil {
				return out, fmt.Errorf("read what %s exposes: %w", inQuotes(l.OtherN), err)
			}
			exposed[l.Other] = items
		}
		m.Commit = commits[l.Other]
		for _, e := range items {
			if slices.Contains(m.Names, e.Name) {
				m.Now = append(m.Now, e)
			}
		}
		if m.Touched {
			used = append(used, l.Node)
		}
		out.Links = append(out.Links, m)
	}
	if len(out.Links) == 0 {
		return out, nil
	}
	if out.Graph, err = graphHash(out.Project.Folder); err != nil {
		return out, err
	}
	if err := clean(out.Project); err != nil {
		return out, err
	}
	if len(used) > 0 {
		if out.Nodes, err = nodesOf(out.Project, used); err != nil {
			return out, err
		}
	}
	out.Digest = digest(out)
	return out, nil
}

// Draft is a change set of a catch-up, as a model gives it: the manifest of
// an edit is JSON text.
type catchUpDraft struct {
	Project string      `json:"project"`
	Digest  string      `json:"digest"`
	Edits   []DraftEdit `json:"edits"`
	Why     string      `json:"why"`
}

// A DraftEdit is an edit of one node as a model gives it. Its manifest is the
// JSON text of the keys to write.
type DraftEdit struct {
	Node     string `json:"node"`
	Manifest string `json:"manifest"`
	Text     string `json:"text"`
}

// edits turns the draft into edits of the touched nodes, and words what they
// change.
func (b behindProject) edits(x catchUpDraft) ([]arch.Edit, []string, error) {
	return editsOf(b.Nodes, x.Edits, "which is not a node whose link is touched")
}

// editsOf turns what a model drafted into edits of the nodes it may edit, and
// words what they change. other says of any other node why it may not.
func editsOf(nodes []UsedBy, drafted []DraftEdit, other string) ([]arch.Edit, []string, error) {
	var edits []arch.Edit
	var rows []string
	seen := map[string]bool{}
	for _, e := range drafted {
		i := slices.IndexFunc(nodes, func(n UsedBy) bool { return n.ID == e.Node })
		if i < 0 {
			return nil, nil, fmt.Errorf("it edits %q, %s", line(e.Node, 80), other)
		}
		node := nodes[i]
		if seen[e.Node] {
			return nil, nil, fmt.Errorf("it edits %s twice", inQuotes(node.Name))
		}
		seen[e.Node] = true
		edit := arch.Edit{Op: "change", Node: e.Node}
		var was map[string]json.RawMessage
		if err := json.Unmarshal([]byte(node.Manifest), &was); err != nil {
			return nil, nil, err
		}
		var manifest map[string]any
		if e.Manifest != "" {
			if err := json.Unmarshal([]byte(e.Manifest), &manifest); err != nil {
				return nil, nil, fmt.Errorf("the manifest of its edit of %s is not a JSON object", inQuotes(node.Name))
			}
		}
		keys := make([]string, 0, len(manifest))
		for k := range manifest {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if !slices.Contains(editable, k) {
				return nil, nil, fmt.Errorf("it writes %q, and only %s may be written", line(k, 40), strings.Join(editable, ", "))
			}
			next, err := json.Marshal(manifest[k])
			if err != nil {
				return nil, nil, err
			}
			old := "(none)"
			if v, ok := was[k]; ok {
				old = string(v)
			}
			rows = append(rows, row(node.Name, k, old, string(next)))
		}
		if e.Text != "" && strings.TrimSpace(e.Text) != strings.TrimSpace(node.Text) {
			text := e.Text
			edit.Text = &text
			rows = append(rows, row(node.Name, "text", node.Text, text))
		}
		if len(manifest) == 0 && edit.Text == nil {
			return nil, nil, fmt.Errorf("its edit of %s changes nothing", inQuotes(node.Name))
		}
		if len(manifest) > 0 {
			data, err := json.Marshal(manifest)
			if err != nil {
				return nil, nil, err
			}
			edit.Manifest = data
		}
		edits = append(edits, edit)
	}
	return edits, rows, nil
}

// maxOld is what is shown of the value an edit replaces.
const maxOld = 4000

// row words one edit. The new value is what gets written, so it is never cut:
// a summary too long to hold it is refused.
func row(node, key, old, next string) string {
	shown, label := line(old, maxOld), "old"
	if shown != line(old, len(old)) {
		label = fmt.Sprintf("old (its start only; it has %d bytes)", len(old))
	}
	return fmt.Sprintf("  %s, %s\n    %s: %s\n    new: %s", inQuotes(node), key, label, shown, line(next, len(next)))
}

func (b behindProject) summary(x catchUpDraft, rows []string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "Bring project %s forward.\n", inQuotes(b.Project.Name))
	for _, m := range b.Links {
		fmt.Fprintf(&s, "\n%s requires %s of project %s: from %s to %s (commit %s).\n", inQuotes(m.NodeName), named(m.Names, m.Item), inQuotes(m.OtherN), line(m.From, maxName), line(m.To, maxName), shortCommit(m.Commit))
		var walked []string
		for _, v := range m.Versions {
			walked = append(walked, line(v.Version, maxName)+map[string]string{"yes": " changes it", "no": " does not change it", "unknown": " may change it"}[v.Changes])
		}
		if len(walked) > 0 {
			fmt.Fprintf(&s, "  versions: %s\n", strings.Join(walked, "; "))
		}
		if m.Touched {
			s.WriteString("  what it uses is not what was checked\n")
			for _, e := range m.Now {
				fmt.Fprintf(&s, "  now: %s: %s\n", inQuotes(e.Name), line(strings.Join(append(slices.Clone(e.Promises), e.Budgets...), "; "), maxText))
			}
			fmt.Fprintf(&s, "  %s\n", unshown)
		} else {
			s.WriteString("  what it uses is unchanged\n")
		}
	}
	switch {
	case !b.touched():
		s.WriteString("\nNo change reaches anything the project uses, so no fix is drafted.\n")
	case len(rows) == 0:
		fmt.Fprintf(&s, "\nNo fix is proposed. Why, in the model's words: %s\n", line(x.Why, 2000))
	default:
		fmt.Fprintf(&s, "\nFixes, drafted by a model and checked by forma:\n%s\nWhy, in the model's words: %s\n", strings.Join(rows, "\n"), line(x.Why, 2000))
	}
	fmt.Fprintf(&s, "\nWhat will change, in %s only:\n", b.Project.Folder)
	for _, m := range b.Links {
		fmt.Fprintf(&s, "  - the record of the link of %s to %s moves to commit %s of %s (%s)\n", inQuotes(m.NodeName), named(m.Names, m.Item), shortCommit(m.Commit), inQuotes(m.OtherN), line(m.To, maxName))
	}
	if len(rows) > 0 {
		s.WriteString("  - the fixes above are made\n")
	}
	s.WriteString("All of it is one change set, accepted and committed once.\n")
	s.WriteString("\nApproving does all of it. Rejecting changes nothing")
	if b.touched() {
		s.WriteString("; a reason asks for another draft")
	}
	s.WriteString(".")
	return s.String()
}

const maxNode = 20000

// nodesOf reads the parts of the nodes that a change set of a catch-up may
// write, as change read gives them.
func nodesOf(p workProject, ids []string) ([]UsedBy, error) {
	args := []string{"change", "read", "--project", p.ID}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
		args = append(args, "--node", id)
	}
	var read readAnswer
	if err := askSelf(&read, args...); err != nil {
		return nil, err
	}
	out := []UsedBy{}
	for _, n := range read.Nodes {
		var all map[string]any
		if err := json.Unmarshal(n.Manifest, &all); err != nil {
			return nil, fmt.Errorf("unrecognized manifest of %s: %w", inQuotes(n.Name), err)
		}
		part := map[string]any{}
		for _, k := range editable {
			if v, ok := all[k]; ok {
				part[k] = v
			}
		}
		m, err := json.Marshal(part)
		if err != nil {
			return nil, err
		}
		if len(m)+len(n.Text) > maxNode {
			return nil, fmt.Errorf("the node %s is too large for one model turn", inQuotes(n.Name))
		}
		out = append(out, UsedBy{n.ID, n.Name, string(m), n.Text})
	}
	return out, nil
}

// request is the change that a draft asks for: the records move and the fixes
// are made, as one change of the graph that was read.
func (b behindProject) request(x catchUpDraft, edits []arch.Edit) changeRequest {
	req := changeRequest{Graph: b.Graph, Text: why(x), Undo: "cheap", Edits: edits, Message: catchUpMessage}
	for _, m := range b.Links {
		req.Links = append(req.Links, project.LinkOp{Do: project.LinkMove, Node: m.Node, Project: m.Other, Item: m.Item, At: m.Commit})
	}
	return req
}

// changed runs a change command of this program with the request.
func tryLinks(verb string, p workProject, req changeRequest) (changeAnswer, error) {
	var a changeAnswer
	data, err := json.Marshal(req)
	if err != nil {
		return a, err
	}
	out, said, code := runSelf(data, "change", verb, "--project", p.ID, "-")
	if code != ExitOK {
		var no changeRefused
		if json.Unmarshal(out, &no) == nil && no.Why != "" {
			return a, errors.New(no.Why)
		}
		return a, errors.New(strings.TrimSpace(said))
	}
	return a, json.Unmarshal(out, &a)
}

// catchUpChecked is what code and forma say of a draft before a person sees it.
func catchUpChecked(h project.Home, x catchUpDraft) (behindProject, []arch.Edit, workChecked, error) {
	b, err := behindLinks(h, x.Project)
	if err != nil {
		return b, nil, workChecked{}, err
	}
	if len(b.Links) == 0 || b.Digest != x.Digest {
		return b, nil, workChecked{Refused: changedSince, Stale: true}, nil
	}
	edits, rows, err := b.edits(x)
	if err != nil {
		return b, nil, workChecked{Refused: err.Error()}, nil
	}
	if _, err := tryLinks("try", b.Project, b.request(x, edits)); err != nil {
		return b, nil, workChecked{Refused: "forma refuses it: " + line(err.Error(), 2000)}, nil
	}
	summary := marked(b.summary(x, rows))
	if len(summary) > maxSummary {
		return b, nil, workChecked{Refused: "it is too long to show whole: change less"}, nil
	}
	return b, edits, workChecked{OK: true, Summary: summary}, nil
}

func why(x catchUpDraft) string {
	if w := line(x.Why, 2000); w != "" {
		return w
	}
	return "Catches up with the projects this one requires."
}

func catchUpCheck(h project.Home, x catchUpDraft) (workChecked, error) {
	_, _, v, err := catchUpChecked(h, x)
	return v, err
}

const catchUpMessage = "Catch up with the projects this one requires"

// A keptRequest is what a draft asked for when it was applied.
type keptRequest struct {
	Draft   string        `json:"draft"`
	Request changeRequest `json:"request"`
}

// catchUpApply applies an approved draft with change apply. The request of an
// applied draft is remembered, so that asked again it is answered as applied:
// by then nothing is behind.
func catchUpApply(h project.Home, x catchUpDraft) (workApplied, error) {
	p, err := workProjectOf(h, x.Project)
	if err != nil {
		return workApplied{}, err
	}
	// The request applied last of each project stays; it is written over.
	kept := filepath.Join(h.Dir, workFolder, "catch-up-"+p.ID+".json")
	b, edits, v, err := catchUpChecked(h, x)
	if err != nil {
		return workApplied{Why: "nothing was changed: " + line(err.Error(), 2000)}, nil
	}
	req := b.request(x, edits)
	if !v.OK {
		// Asked again after it was applied: change apply knows the request.
		var last keptRequest
		data, err := os.ReadFile(kept)
		if !v.Stale || err != nil || json.Unmarshal(data, &last) != nil || last.Draft != digest(x) {
			return workApplied{Why: v.Refused}, nil
		}
		req = last.Request
	} else {
		data, err := json.Marshal(keptRequest{digest(x), req})
		if err == nil {
			err = atomicfile.Write(kept, data)
		}
		if err != nil {
			return workApplied{}, err
		}
	}
	a, err := tryLinks("apply", p, req)
	if err != nil {
		return workApplied{Why: "nothing was changed: " + line(err.Error(), 2000)}, nil
	}
	if !a.Applied {
		return workApplied{Why: v.Refused}, nil
	}
	return workApplied{Applied: true}, nil
}
