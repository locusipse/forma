package extract

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/arch"
)

// The steps of a drawing, top down.
const (
	Atlas    = "atlas"    // the systems and what each needs of another
	Parts    = "parts"    // the components of one system
	Features = "features" // what one system can do
)

// The bounds of one proposal, so that all of it is shown at one approval.
const (
	maxNodes     = 25
	maxQuestions = 8
	maxRequires  = 8
	maxCode      = 4
	maxName      = 48
	maxIntent    = 240
	maxQuestion  = 400
	maxWhy       = 160
	maxSummary   = 14500
)

var (
	componentKinds = []string{"service", "library", "command-line", "data-model"}
	nodeName       = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// A Reply is what a model proposes.
type Reply struct {
	Nodes     []ReplyNode     `json:"nodes"`
	Questions []ReplyQuestion `json:"questions"`
}

// A ReplyNode is one node a model proposes.
type ReplyNode struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Intent   string  `json:"intent"`
	Audience string  `json:"audience"`
	Code     []Place `json:"code"`
	Requires []struct {
		Name string `json:"name"`
		Why  string `json:"why"`
	} `json:"requires"`
}

// A ReplyQuestion is something the code does not answer.
type ReplyQuestion struct {
	About    string   `json:"about"` // a node's name, or "" for the scope of the step
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

// A Node is an architecture or feature node of the graph, with the code it was
// drawn from, when it says.
type Node struct {
	ID     string  `json:"-"`
	Name   string  `json:"name"` // the dotted name
	Label  string  `json:"-"`    // its own name
	Kind   string  `json:"kind"`
	Intent string  `json:"intent,omitempty"`
	System string  `json:"-"` // the label of the system it is or is in
	Code   []Place `json:"code,omitempty"`
	node   *arch.Node
}

// From writes the code of a node as its from: repository:path, path @ revision,
// one group for each repository.
func From(places []Place, revisions map[string]string) string {
	var repos []string
	by := map[string][]string{}
	for _, p := range places {
		if by[p.Repository] == nil {
			repos = append(repos, p.Repository)
		}
		file := p.Path
		if file == "" {
			file = "."
		}
		by[p.Repository] = append(by[p.Repository], file)
	}
	var groups []string
	for _, r := range repos {
		groups = append(groups, r+":"+strings.Join(by[r], ", ")+" @ "+revisions[r])
	}
	return strings.Join(groups, "; ")
}

var fromGroup = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9._-]*):(.+) @ [0-9a-f]{40,64}$`)

// ParseFrom reads the places of a from that From wrote, and nil for another.
func ParseFrom(from string) []Place {
	var out []Place
	for _, group := range strings.Split(from, "; ") {
		m := fromGroup.FindStringSubmatch(group)
		if m == nil {
			return nil
		}
		for _, p := range strings.Split(m[2], ", ") {
			if p == "." {
				p = ""
			}
			out = append(out, Place{m[1], p})
		}
	}
	return out
}

// Nodes lists the nodes of the graph that a drawing adds to and never changes,
// in the graph's order.
func Nodes(g *arch.Graph) []Node {
	var out []Node
	for _, n := range g.Nodes {
		if fam, _ := arch.FamilyOf(n.Kind); fam != arch.FamilyArchitecture && fam != arch.FamilyIntent || n.Kind == arch.ProductKind {
			continue
		}
		system := ""
		for c, hops := n, 0; c != nil && hops < len(g.Nodes); c, hops = c.Parent, hops+1 {
			if c.Kind == "system" {
				system = c.Name
			}
		}
		out = append(out, Node{ID: n.ID, Name: n.Path, Label: n.Name, Kind: n.Kind, Intent: n.Manifest.Intent,
			System: system, Code: ParseFrom(n.Manifest.From), node: n})
	}
	return out
}

// A Plan is what one approval adds.
type Plan struct {
	Edits     []arch.Edit `json:"-"`
	Added     []Added     `json:"added"`
	Questions []string    `json:"questions"`
	Notes     []string    `json:"notes"`
	Summary   string      `json:"summary"`
}

// An Added is one node of a plan.
type Added struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Empty reports whether the plan adds nothing.
func (p *Plan) Empty() bool { return len(p.Added) == 0 && len(p.Questions) == 0 }

// A Step is one drawing to check.
type Step struct {
	Name   string
	System *arch.Node // nil for the atlas
}

// badText says what is wrong with a text that is shown to a person, or "".
func badText(s string, most int) string {
	switch {
	case strings.TrimSpace(s) == "":
		return "is empty"
	case len(s) > most:
		return fmt.Sprintf("is longer than %d bytes", most)
	case !utf8.ValidString(s) || strings.ContainsFunc(s, unseen):
		return "holds a line end or another control character"
	}
	return ""
}

type proposedNode struct {
	ReplyNode
	label    string
	requires []string // targets: labels of new nodes and IDs of old ones
	said     []string // the same in words
}

// Check holds a reply against the facts and the graph. The second value says
// what is wrong with the reply, for its author to mend; nothing is made then.
func Check(g *arch.Graph, f *Facts, step Step, reply Reply) (*Plan, string) {
	bad := func(format string, args ...any) (*Plan, string) { return nil, fmt.Sprintf(format, args...) }
	existing := Nodes(g)
	var scope []Place
	parent, system := "", ""
	for _, n := range g.Nodes {
		if n.Kind == arch.ProductKind {
			parent = n.ID
		}
	}
	if step.Name != Atlas {
		parent, system = step.System.ID, step.System.Name
		scope = ParseFrom(step.System.Manifest.From)
	}
	switch {
	case len(reply.Nodes) > maxNodes:
		return bad("it proposes %d nodes, and %d is the most: propose the ones that matter most", len(reply.Nodes), maxNodes)
	case len(reply.Questions) > maxQuestions:
		return bad("it asks %d questions, and %d is the most", len(reply.Questions), maxQuestions)
	}

	product := ""
	for _, n := range g.Nodes {
		if n.Kind == arch.ProductKind {
			product = n.Name
		}
	}
	siblings := map[string]*Node{} // the nodes already under the parent, by name
	others := map[string]*Node{}   // what else may be required, by name
	for i := range existing {
		n := &existing[i]
		if n.node.Parent != nil && n.node.Parent.ID == parent {
			siblings[n.Label] = n
		}
		if step.Name != Atlas && n.Kind == "system" && n.Label != system {
			others[n.Label] = n
		}
	}
	var drawn []*proposedNode
	byName := map[string]*proposedNode{}
	for i, r := range reply.Nodes {
		p := &proposedNode{ReplyNode: r, label: fmt.Sprintf("@n%d", i+1)}
		what := fmt.Sprintf("node %d (%s)", i+1, r.Name)
		switch {
		case len(r.Name) > maxName || !nodeName.MatchString(r.Name):
			return bad("the name of node %d is not a short name of lower-case words joined by dashes: %q", i+1, r.Name)
		case step.Name == Atlas && r.Name == product:
			return bad("%s: the product is named that already, and no system may be: name it for what it does", what)
		case byName[r.Name] != nil || siblings[r.Name] != nil:
			return bad("%s: there is a node of that name already: propose only what is missing", what)
		case step.Name == Atlas && r.Kind != "system":
			return bad("%s is a %s: the atlas holds systems", what, r.Kind)
		case step.Name == Parts && !slices.Contains(componentKinds, r.Kind):
			return bad("%s is a %s: the parts of a system are a %s", what, r.Kind, strings.Join(componentKinds, ", "))
		case step.Name == Features && r.Kind != "feature":
			return bad("%s is a %s: this step proposes features", what, r.Kind)
		case step.Name == Features && r.Audience != "product" && r.Audience != "internal":
			return bad("%s: the audience of a feature is product or internal", what)
		case len(r.Code) == 0 || len(r.Code) > maxCode:
			return bad("%s: give 1 to %d places of code it comes from", what, maxCode)
		case len(r.Requires) > maxRequires:
			return bad("%s requires more than %d", what, maxRequires)
		}
		if why := badText(r.Intent, maxIntent); why != "" {
			return bad("%s: its intent %s", what, why)
		}
		for _, c := range r.Code {
			if f.Repository(c.Repository) == nil {
				return bad("%s: %q is no repository of the facts", what, c.Repository)
			}
			if !f.Has(c) {
				return bad("%s: %s is not in the facts: give a folder or a file of the repository, or \"\" for all of it", what, c)
			}
			if scope != nil && !slices.ContainsFunc(scope, func(s Place) bool { return s.Holds(c) }) {
				return bad("%s: %s is not code of the system %s", what, c, system)
			}
		}
		if step.Name != Features {
			for _, s := range siblings {
				if samePlaces(s.Code, r.Code) {
					return bad("%s: that code is drawn already, as %s: propose only what is missing", what, s.Name)
				}
			}
		}
		byName[r.Name] = p
		drawn = append(drawn, p)
	}

	// What the reply says a node requires.
	for _, p := range drawn {
		for _, r := range p.Requires {
			var target string
			switch {
			case r.Name == p.Name:
				return bad("%s requires itself", p.Name)
			case byName[r.Name] != nil && step.Name != Features:
				target = byName[r.Name].label
			case siblings[r.Name] != nil && siblings[r.Name].Kind != "feature":
				target = siblings[r.Name].ID
			case others[r.Name] != nil:
				target = others[r.Name].ID
			default:
				return bad("%s requires %q, which is no node it may require", p.Name, r.Name)
			}
			why := ""
			if r.Why != "" {
				if wrong := badText(r.Why, maxWhy); wrong != "" {
					return bad("%s: why it requires %s %s", p.Name, r.Name, wrong)
				}
				why = ": " + r.Why
			}
			if !slices.Contains(p.requires, target) {
				p.requires = append(p.requires, target)
				p.said = append(p.said, r.Name+" (proposed"+why+")")
			}
		}
	}
	notes := derive(f, step, system, existing, drawn)

	plan := &Plan{Added: []Added{}, Questions: []string{}, Notes: notes}
	revisions := f.Revisions()
	for _, p := range drawn {
		m := map[string]any{"kind": p.Kind, "name": p.Name, "parent": parent, "intent": p.Intent,
			"from": From(p.Code, revisions)}
		// The format keeps the code of architecture nodes. A feature holds no
		// code of its own and may not say it.
		if p.Kind == "feature" {
			m["audience"] = p.Audience
		} else {
			m["state"] = "kept"
		}
		if len(p.requires) > 0 {
			var list []map[string]string
			for _, t := range p.requires {
				list = append(list, map[string]string{"node": t})
			}
			m["requires"] = list
		}
		plan.Edits = append(plan.Edits, edit(p.label, m, nil))
		plan.Added = append(plan.Added, Added{p.Name, p.Kind})
	}

	// What the code does not answer.
	asked := map[string]bool{}
	taken := map[string]bool{}
	for _, n := range g.Nodes {
		if n.Kind == "question" {
			text, _ := n.Prose()
			asked[strings.TrimSpace(text)] = true
		}
		if n.Parent != nil && n.Parent.ID == parent {
			taken[n.Name] = true
		}
	}
	var questionLines []string
	for i, q := range reply.Questions {
		what := fmt.Sprintf("question %d", i+1)
		if why := badText(q.Question, maxQuestion); why != "" {
			return bad("%s %s", what, why)
		}
		if len(q.Options) < 2 || len(q.Options) > 5 {
			return bad("%s: give 2 to 5 options", what)
		}
		for _, o := range q.Options {
			if why := badText(o, maxWhy); why != "" {
				return bad("%s: an option %s", what, why)
			}
		}
		about, aboutName := parent, "the project"
		if step.Name != Atlas {
			aboutName = system
		}
		if q.About != "" && q.About != system {
			switch {
			case byName[q.About] != nil:
				about = byName[q.About].label
			case siblings[q.About] != nil:
				about = siblings[q.About].ID
			case others[q.About] != nil:
				about = others[q.About].ID
			default:
				return bad("%s is about %q, which is no node of this step", what, q.About)
			}
			aboutName = q.About
		}
		text := strings.TrimSpace(q.Question)
		if asked[text] {
			continue
		}
		asked[text] = true
		name := questionName(text)
		for n := 2; taken[name] || byName[name] != nil; n++ {
			name = fmt.Sprintf("%s-%d", questionName(text), n)
		}
		taken[name] = true
		body := text
		plan.Edits = append(plan.Edits, edit(fmt.Sprintf("@q%d", i+1), map[string]any{
			"kind": "question", "name": name, "parent": parent, "about": []string{about}, "options": q.Options, "undo": "cheap",
		}, &body))
		plan.Questions = append(plan.Questions, name)
		questionLines = append(questionLines, fmt.Sprintf("? about %s: %s [%s]", aboutName, text, strings.Join(q.Options, " | ")))
	}

	rings := circles(drawn)
	plan.Summary = summary(step, system, revisions, drawn, questionLines, notes, rings)
	plan.Notes = append(plan.Notes, rings...)
	if len(plan.Summary) > maxSummary {
		return bad("the proposal is too long to be shown whole at one approval: propose fewer nodes, or shorter texts")
	}
	return plan, ""
}

func edit(label string, manifest map[string]any, text *string) arch.Edit {
	b, err := json.Marshal(manifest)
	if err != nil {
		panic(err) // strings and lists of strings
	}
	return arch.Edit{Op: arch.OpAdd, Node: label, Manifest: b, Text: text}
}

func questionName(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') })
	name := strings.Join(words[:min(len(words), 5)], "-")
	if name == "" {
		return "open-question"
	}
	return strings.Trim(cutName(name), "-")
}

func cutName(s string) string {
	if len(s) > maxName {
		return s[:maxName]
	}
	return s
}

func samePlaces(a, b []Place) bool {
	key := func(list []Place) string {
		var out []string
		for _, p := range list {
			out = append(out, p.String())
		}
		sort.Strings(out)
		return strings.Join(slices.Compact(out), "\n")
	}
	return len(a) > 0 && key(a) == key(b)
}

// An owner is a node that holds code: an old one or a proposed one.
type owner struct {
	ref, name, system string
	part              bool // a component, not a system
	code              []Place
	fresh             *proposedNode
}

// ownerOf is the node whose code holds a place most closely, a component
// before its system.
func ownerOf(owners []owner, at Place) *owner {
	var best *owner
	length := -1
	for i := range owners {
		for _, c := range owners[i].code {
			if c.Holds(at) && (len(c.Path) > length || len(c.Path) == length && owners[i].part && !best.part) {
				best, length = &owners[i], len(c.Path)
			}
		}
	}
	return best
}

// derive adds what the facts state that a proposed node requires, and returns
// notes about what they state of nodes that are not changed.
func derive(f *Facts, step Step, system string, existing []Node, drawn []*proposedNode) []string {
	var owners []owner
	for _, n := range existing {
		if n.Kind != "feature" && n.Code != nil {
			owners = append(owners, owner{ref: n.ID, name: n.Label, system: n.System, part: n.Kind != "system", code: n.Code})
		}
	}
	for _, p := range drawn {
		if p.Kind == "feature" {
			continue
		}
		o := owner{ref: p.label, name: p.Name, system: system, part: step.Name == Parts, code: p.Code, fresh: p}
		if step.Name == Atlas {
			o.system = p.Name
		}
		owners = append(owners, o)
	}
	require := func(p *proposedNode, to owner) {
		if !slices.Contains(p.requires, to.ref) {
			p.requires = append(p.requires, to.ref)
			p.said = append(p.said, to.name+" (from the code)")
		}
	}
	if step.Name == Features {
		for _, p := range drawn {
			for _, o := range owners {
				if o.part && o.system == system && slices.ContainsFunc(p.Code, func(c Place) bool {
					return slices.ContainsFunc(o.code, func(held Place) bool { return held.Holds(c) })
				}) {
					require(p, o)
				}
			}
		}
		return []string{}
	}
	systems := map[string]owner{}
	var level []owner // for the atlas only the systems
	for _, o := range owners {
		if !o.part {
			systems[o.system] = o
		}
		if step.Name == Parts || !o.part {
			level = append(level, o)
		}
	}
	notes := []string{}
	for _, d := range f.Dependencies {
		from, to := ownerOf(level, d.From), ownerOf(level, d.To)
		if from == nil || to == nil || from.ref == to.ref {
			continue
		}
		// A part is not required from the system it is in, nor its system by it.
		if from.system == to.system && from.part != to.part {
			continue
		}
		if from.fresh != nil {
			require(from.fresh, *to)
			continue
		}
		// A node that already requires the system needs no word about its part.
		if to.fresh != nil && !requires(existing, from.ref, to.ref) && !requires(existing, from.ref, systems[to.system].ref) {
			note := fmt.Sprintf("%s needs %s, by %s; %s was there already and is not changed", from.name, to.name, d.By, from.name)
			if !slices.Contains(notes, note) && len(notes) < 10 {
				notes = append(notes, note)
			}
		}
	}
	return notes
}

func requires(nodes []Node, from, to string) bool {
	for _, n := range nodes {
		if n.ID == from {
			return slices.ContainsFunc(n.node.Manifest.Requires, func(r arch.Requirement) bool { return r.Node == to })
		}
	}
	return false
}

// circles names the proposed nodes that require each other, directly or through
// others: forma plan refuses a graph that holds such a ring. A node of the graph
// requires none of them, so a ring holds proposed nodes alone.
func circles(drawn []*proposedNode) []string {
	byLabel := map[string]*proposedNode{}
	for _, p := range drawn {
		byLabel[p.label] = p
	}
	reaches := map[*proposedNode]map[*proposedNode]bool{}
	for _, p := range drawn {
		seen := map[*proposedNode]bool{}
		next := []*proposedNode{p}
		for len(next) > 0 {
			at := next[0]
			next = next[1:]
			for _, label := range at.requires {
				if to := byLabel[label]; to != nil && !seen[to] {
					seen[to] = true
					next = append(next, to)
				}
			}
		}
		reaches[p] = seen
	}
	var out []string
	named := map[*proposedNode]bool{}
	for _, p := range drawn {
		if named[p] || !reaches[p][p] {
			continue
		}
		var ring []string
		for _, q := range drawn {
			if reaches[p][q] && reaches[q][p] {
				named[q] = true
				ring = append(ring, q.Name)
			}
		}
		out = append(out, strings.Join(ring, ", ")+" need each other in a circle, which forma plan refuses")
	}
	return out
}

func count(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func summary(step Step, system string, revisions map[string]string, drawn []*proposedNode, questions, notes, rings []string) string {
	title := "The systems of the project, drawn from its code."
	switch step.Name {
	case Parts:
		title = "The parts of the system " + system + ", drawn from its code."
	case Features:
		title = "What the system " + system + " can do, drawn from its code."
	}
	out := []string{title}
	var repos []string
	for name := range revisions {
		repos = append(repos, name+" at "+revisions[name][:12])
	}
	sort.Strings(repos)
	out = append(out, "Code read: "+strings.Join(repos, ", "), "")
	for _, p := range drawn {
		kind := p.Kind
		if p.Kind == "feature" {
			kind += ", " + p.Audience
		}
		var code []string
		for _, c := range p.Code {
			code = append(code, c.String())
		}
		out = append(out, "+ "+p.Name+" ("+kind+"): "+p.Intent, "    code: "+strings.Join(code, ", "))
		if len(p.said) > 0 {
			out = append(out, "    needs: "+strings.Join(p.said, "; "))
		}
	}
	if len(questions) > 0 {
		out = append(append(out, "", "Questions the code does not answer, kept open:"), questions...)
	}
	if len(notes) > 0 {
		out = append(out, "", "Not changed:")
		for _, n := range notes {
			out = append(out, "- "+n)
		}
	}
	if len(rings) > 0 {
		out = append(out, "", "To correct before you approve:")
		for _, r := range rings {
			out = append(out, "- "+r+".")
		}
	}
	out = append(out, "", fmt.Sprintf("Approve adds %d %s and %d %s to the project's graph, as one commit.",
		len(drawn), count(len(drawn), "node", "nodes"), len(questions), count(len(questions), "question", "questions")))
	return strings.Join(out, "\n")
}
