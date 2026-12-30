package cli

// What repair and catch-up read of a project, through the commands anyone can
// use.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/locusipse/forma/internal/project"
)

// Project is a project of this machine.
type workProject struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

// Link is one link of a project, as `forma link list --json` gives it.
type workLink struct {
	Node     string     `json:"node"`
	NodeName string     `json:"node_name"`
	Other    string     `json:"other_project"`
	OtherN   string     `json:"other_project_name"`
	Item     string     `json:"item"`
	Names    []string   `json:"item_names"`
	Follow   string     `json:"follow"`
	Checked  workRecord `json:"checked"`
	State    string     `json:"state"`
	Behind   *int       `json:"versions_behind"`
	Versions []struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
		Changes *bool  `json:"changes_item"`
	} `json:"versions"`
	Uncommitted bool   `json:"uncommitted"`
	Problem     string `json:"problem"`
}

// workRecord is what a link was last checked against.
type workRecord struct {
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit"`
}

func (r workRecord) String() string {
	if r.Version != "" {
		return "version " + r.Version
	}
	return "commit " + shortCommit(r.Commit)
}

const (
	stateBroken     = project.LinkBroken
	stateChanged    = project.LinkChanged
	stateUnresolved = project.LinkUnresolved
)

type linkReport struct {
	Project string     `json:"project"`
	Links   []workLink `json:"links"`
}

// links reads the links of the project ref, or of the current directory when
// ref is "".
func readLinks(ref string) (linkReport, error) {
	args := []string{"link", "list", "--json"}
	if ref != "" {
		args = append(args, "--project", ref)
	}
	var r linkReport
	err := askSelf(&r, args...)
	return r, err
}

// exposedItem is one name a project exposes now, with what it says of it.
type exposedItem struct {
	Name     string   `json:"name"`
	Node     string   `json:"node"`
	Promises []string `json:"promises"`
	Budgets  []string `json:"budgets"`
}

type workEvals struct {
	Evals []struct {
		Kind    string `json:"kind"`
		Text    string `json:"text"`
		Subject string `json:"subject"`
		Under   string `json:"under"` // the limit of a budget
	} `json:"evals"`
}

const (
	maxExposed = 200
	maxText    = 600
)

// exposed reads the names a project's graph exposes with a promise or a
// budget: forma has no command that lists the exposed items, and `query
// evals` names these. A name that two nodes expose is left out, as no command
// can link to it by name. usable says which names are wanted.
func exposedBy(folder string, usable func(name string) bool) ([]exposedItem, error) {
	var status struct {
		Nodes []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Total int    `json:"total"`
		} `json:"nodes"`
	}
	if err := askSelf(&status, "query", folder, "status"); err != nil {
		return nil, err
	}
	found := map[string]*exposedItem{}
	twice := map[string]bool{}
	var order []string
	for _, n := range status.Nodes {
		if n.Total == 0 {
			continue
		}
		var e workEvals
		if err := askSelf(&e, "query", folder, "evals", n.ID); err != nil {
			return nil, err
		}
		for _, v := range e.Evals {
			if v.Kind != "promise" && v.Kind != "budget" {
				continue
			}
			for _, name := range strings.Split(v.Subject, ", ") {
				// A name is an argument of forma link add: one that would be
				// read as a flag is left out.
				if name == "" || strings.HasPrefix(name, "-") || !usable(name) {
					continue
				}
				x := found[name]
				if x == nil {
					x = &exposedItem{Name: name, Node: n.Name, Promises: []string{}, Budgets: []string{}}
					found[name] = x
					order = append(order, name)
				} else if x.Node != n.Name {
					twice[name] = true
					continue
				}
				if v.Kind == "promise" {
					x.Promises = append(x.Promises, line(v.Text, maxText))
				} else {
					x.Budgets = append(x.Budgets, line(budget(v.Text, v.Under), maxText))
				}
			}
		}
	}
	out := []exposedItem{}
	for _, name := range order {
		if !twice[name] && len(out) < maxExposed {
			out = append(out, *found[name])
		}
	}
	return out, nil
}

// Node is what a requiring node says of itself.
type workNode struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Intent string   `json:"intent"`
	Says   []string `json:"says"`
}

func requiringNode(folder, id string) (workNode, error) {
	n := workNode{Says: []string{}}
	var q struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Intent string `json:"intent"`
	}
	if err := askSelf(&q, "query", folder, "node", id); err != nil {
		return n, err
	}
	var e workEvals
	if err := askSelf(&e, "query", folder, "evals", id); err != nil {
		return n, err
	}
	n.ID, n.Name, n.Intent = q.ID, q.Name, line(q.Intent, maxText)
	for _, v := range e.Evals {
		if len(n.Says) < 30 {
			n.Says = append(n.Says, line(v.Kind+": "+budget(v.Text, v.Under)+" "+v.Subject, maxText))
		}
	}
	return n, nil
}

// budget words what is measured with its limit, when it has one.
func budget(measure, under string) string {
	if under == "" {
		return measure
	}
	return measure + " under " + under
}

// unshown is said wherever a person approves what another project exposes.
const unshown = "forma does not show what an item takes, gives or fails, or what it said before: look at that commit for them."

func shortCommit(commit string) string { return commit[:min(12, len(commit))] }

// named words the names of the item with the ID. When one cannot be shown as
// it is, the ID says which item is meant.
func named(names []string, id string) string {
	if len(names) == 0 {
		return inQuotes(id)
	}
	all := make([]string, len(names))
	unshowable := false
	for i, name := range names {
		all[i] = inQuotes(name)
		unshowable = unshowable || !fits(name)
	}
	s := strings.Join(all, ", ")
	if unshowable {
		s += " (ID " + inQuotes(id) + ")"
	}
	return s
}

// head is the last commit of a project's folder, which is what a link records.
func head(folder string) (string, error) {
	if commit := project.Head(folder); commit != "" {
		return commit, nil
	}
	return "", fmt.Errorf("%s has no commit", folder)
}

// selfRun runs a command of this program, as another process would.
func selfRun(stdin []byte, args ...string) ([]byte, error) {
	out, said, code := runSelf(stdin, args...)
	if code != ExitOK {
		why := strings.TrimSpace(strings.TrimPrefix(said, "forma: "))
		if why == "" {
			why = fmt.Sprintf("exit status %d", code)
		}
		return out, fmt.Errorf("forma %s: %s", args[0], why)
	}
	return out, nil
}

// askSelf runs a command that answers in JSON.
func askSelf(into any, args ...string) error {
	out, err := selfRun(nil, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, into); err != nil {
		return fmt.Errorf("unrecognized answer of forma %s: %w", args[0], err)
	}
	return nil
}
