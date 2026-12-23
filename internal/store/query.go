package store

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/locusipse/forma/internal/arch"
)

// A Ref names a node in an answer.
type Ref struct {
	ID    string `json:"id"`
	Short string `json:"short"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
}

// EncodeJSON is how every answer is written: two-space indent, no HTML
// escapes, a newline at the end.
func EncodeJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (v *sqliteView) Query(name string, args ...string) ([]byte, error) {
	spec, ok := QuerySpecOf(name)
	if !ok {
		return nil, fail(ErrUsage, "%q is not a query (the queries are %s)", name, queryNames())
	}
	if len(args) < spec.min || len(args) > spec.max {
		return nil, fail(ErrUsage, "usage: %s %s", name, spec.Args)
	}
	var (
		out any
		err error
	)
	switch name {
	case "node":
		out, err = v.node(args[0])
	case "neighbours":
		out, err = v.neighbours(args[0])
	case "closure":
		out, err = v.closure(args[0])
	case "thread":
		out, err = v.thread(args[0])
	case "dependents":
		out, err = v.dependents(args[0])
	case "evals":
		out, err = v.evals(args[0])
	case "status":
		out, err = v.status(args)
	case "queue":
		out, err = v.queue(args)
	case "record":
		out, err = v.record(args)
	case "inbox":
		out, err = v.inbox()
	case "gaps":
		out, err = v.gaps()
	case "shape":
		out, err = v.shape()
	}
	if err != nil {
		return nil, err
	}
	return EncodeJSON(out)
}

func queryNames() string {
	var names []string
	for _, q := range Queries {
		names = append(names, q.Name)
	}
	return strings.Join(names, ", ")
}

// refs reads every node as a Ref, in file order.
func (v *sqliteView) refs() ([]Ref, error) {
	rows, err := v.db.Query(`SELECT id, short, kind, name FROM nodes ORDER BY ord`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ref
	for rows.Next() {
		var r Ref
		if err := rows.Scan(&r.ID, &r.Short, &r.Kind, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// resolve finds the node a reference names, as the graph does: a dotted
// name first, then a unique ending of an ID.
func (v *sqliteView) resolve(ref string) (Ref, error) {
	all, err := v.refs()
	if err != nil {
		return Ref{}, err
	}
	var ends []Ref
	for _, r := range all {
		if r.Name == ref {
			return r, nil
		}
		if arch.IDMatches(r.ID, ref) {
			ends = append(ends, r)
		}
	}
	switch len(ends) {
	case 0:
		return Ref{}, fail(ErrNotFound, "no node is named or has an ID ending %q", ref)
	case 1:
		return ends[0], nil
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i].ID < ends[j].ID })
	var ids []string
	for _, r := range ends {
		ids = append(ids, r.ID)
	}
	return Ref{}, fail(ErrNotFound, "%q ends %d IDs: %s", ref, len(ids), strings.Join(ids, ", "))
}

func (v *sqliteView) refOf(id string) (Ref, error) {
	var r Ref
	err := v.db.QueryRow(`SELECT id, short, kind, name FROM nodes WHERE id = ?`, id).Scan(&r.ID, &r.Short, &r.Kind, &r.Name)
	return r, err
}

func (v *sqliteView) refRows(query string, args ...any) ([]Ref, error) {
	rows, err := v.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Ref{}
	for rows.Next() {
		var r Ref
		if err := rows.Scan(&r.ID, &r.Short, &r.Kind, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type nodeAnswer struct {
	Ref
	Parent     *Ref           `json:"parent"`
	System     string         `json:"system,omitempty"`
	File       string         `json:"file"`
	Line       int            `json:"line"`
	Col        int            `json:"col"`
	Intent     string         `json:"intent,omitempty"`
	Text       string         `json:"text,omitempty"`
	Audience   string         `json:"audience,omitempty"`
	Class      string         `json:"class,omitempty"`
	State      string         `json:"state,omitempty"`
	Flagged    bool           `json:"flagged"`
	Pattern    string         `json:"pattern,omitempty"`
	Version    string         `json:"pattern_version,omitempty"`
	Status     string         `json:"status,omitempty"`
	Undo       string         `json:"undo,omitempty"`
	MintedAt   string         `json:"minted_at"`
	Children   []Ref          `json:"children"`
	Requires   int            `json:"requires"`
	RequiredBy int            `json:"required_by"`
	Evals      map[string]int `json:"evals"` // by status; results of another graph than this one count as stale
}

func (v *sqliteView) node(ending string) (any, error) {
	ref, err := v.resolve(ending)
	if err != nil {
		return nil, err
	}
	a := nodeAnswer{Ref: ref, Evals: map[string]int{}}
	var parent string
	var flagged int
	var minted int64
	err = v.db.QueryRow(`SELECT parent, system, file, line, col, intent, text, audience, class, state, flagged,
		pattern, version, status, undo, minted_ms FROM nodes WHERE id = ?`, ref.ID).Scan(
		&parent, &a.System, &a.File, &a.Line, &a.Col, &a.Intent, &a.Text, &a.Audience, &a.Class, &a.State, &flagged,
		&a.Pattern, &a.Version, &a.Status, &a.Undo, &minted)
	if err != nil {
		return nil, err
	}
	a.Flagged = flagged == 1
	a.MintedAt = mintedAt(minted)
	if parent != "" {
		p, err := v.refOf(parent)
		if err != nil {
			return nil, err
		}
		a.Parent = &p
	}
	if a.Children, err = v.refRows(`SELECT id, short, kind, name FROM nodes WHERE parent = ? ORDER BY ord`, ref.ID); err != nil {
		return nil, err
	}
	if err := v.db.QueryRow(`SELECT COUNT(*) FROM edges WHERE src = ? AND rel = 'requires'`, ref.ID).Scan(&a.Requires); err != nil {
		return nil, err
	}
	if err := v.db.QueryRow(`SELECT COUNT(*) FROM edges WHERE dst = ? AND rel = 'requires'`, ref.ID).Scan(&a.RequiredBy); err != nil {
		return nil, err
	}
	counts, err := v.rollups(ref.ID)
	if err != nil {
		return nil, err
	}
	for status, n := range counts[ref.ID].byStatus() {
		a.Evals[status] = n
	}
	return a, nil
}

func mintedAt(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

type edgeRef struct {
	Ref
	Uses []Use `json:"uses"`
}

func (v *sqliteView) edgeRefs(query, id string) ([]edgeRef, error) {
	rows, err := v.db.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []edgeRef{}
	for rows.Next() {
		var e edgeRef
		var uses string
		if err := rows.Scan(&e.ID, &e.Short, &e.Kind, &e.Name, &uses); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(uses), &e.Uses); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (v *sqliteView) neighbours(ending string) (any, error) {
	ref, err := v.resolve(ending)
	if err != nil {
		return nil, err
	}
	out, err := v.edgeRefs(`SELECT n.id, n.short, n.kind, n.name, e.uses FROM edges e JOIN nodes n ON n.id = e.dst
		WHERE e.src = ? AND e.rel = 'requires' ORDER BY n.name, n.id, e.ord`, ref.ID)
	if err != nil {
		return nil, err
	}
	in, err := v.edgeRefs(`SELECT n.id, n.short, n.kind, n.name, e.uses FROM edges e JOIN nodes n ON n.id = e.src
		WHERE e.dst = ? AND e.rel = 'requires' ORDER BY n.name, n.id, e.ord`, ref.ID)
	if err != nil {
		return nil, err
	}
	return struct {
		Node       Ref       `json:"node"`
		Requires   []edgeRef `json:"requires"`
		RequiredBy []edgeRef `json:"required_by"`
	}{ref, out, in}, nil
}

// A Step is a node reached along requires edges and how many edges away it is.
type Step struct {
	Ref
	System string `json:"system,omitempty"`
	Depth  int    `json:"depth"`
}

// walk follows the requires edges from a node, forward or backward, and
// returns what it reaches with the fewest edges that reach it, nearest
// first and by name within a depth. It stops on a cycle.
func (v *sqliteView) walk(start string, forward bool) ([]Step, error) {
	from, to := "src", "dst"
	if !forward {
		from, to = to, from
	}
	rows, err := v.db.Query(`SELECT ` + from + `, ` + to + ` FROM edges WHERE rel = 'requires' ORDER BY src, ord`)
	if err != nil {
		return nil, err
	}
	next := map[string][]string{}
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			rows.Close()
			return nil, err
		}
		next[a] = append(next[a], b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	depth := map[string]int{start: 0}
	frontier := []string{start}
	for d := 1; len(frontier) > 0; d++ {
		var after []string
		for _, id := range frontier {
			for _, to := range next[id] {
				if _, seen := depth[to]; !seen {
					depth[to] = d
					after = append(after, to)
				}
			}
		}
		frontier = after
	}
	delete(depth, start)
	out := []Step{}
	for id, d := range depth {
		var s Step
		s.Depth = d
		err := v.db.QueryRow(`SELECT id, short, kind, name, system FROM nodes WHERE id = ?`, id).Scan(&s.ID, &s.Short, &s.Kind, &s.Name, &s.System)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Depth != b.Depth {
			return a.Depth < b.Depth
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return out, nil
}

func (v *sqliteView) closure(ending string) (any, error) {
	ref, err := v.resolve(ending)
	if err != nil {
		return nil, err
	}
	steps, err := v.walk(ref.ID, true)
	if err != nil {
		return nil, err
	}
	return struct {
		Node     Ref    `json:"node"`
		Requires []Step `json:"requires"`
	}{ref, steps}, nil
}

func (v *sqliteView) thread(ending string) (any, error) {
	ref, err := v.resolve(ending)
	if err != nil {
		return nil, err
	}
	if ref.Kind != "feature" {
		return nil, fail(ErrWrongKind, "%q is a %s; a thread is of a feature", ref.Name, ref.Kind)
	}
	steps, err := v.walk(ref.ID, true)
	if err != nil {
		return nil, err
	}
	return struct {
		Feature    Ref    `json:"feature"`
		Components []Step `json:"components"`
	}{ref, steps}, nil
}

func (v *sqliteView) dependents(ending string) (any, error) {
	ref, err := v.resolve(ending)
	if err != nil {
		return nil, err
	}
	if fam, _ := arch.FamilyOf(ref.Kind); fam != arch.FamilyArchitecture {
		return nil, fail(ErrWrongKind, "%q is a %s; dependents are of a component", ref.Name, ref.Kind)
	}
	steps, err := v.walk(ref.ID, false)
	if err != nil {
		return nil, err
	}
	features := []Step{}
	for _, s := range steps {
		if s.Kind == "feature" {
			features = append(features, s)
		}
	}
	return struct {
		Component Ref    `json:"component"`
		Features  []Step `json:"features"`
	}{ref, features}, nil
}

type evalAnswer struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Text    string          `json:"text"`
	Subject string          `json:"subject,omitempty"`
	Under   string          `json:"under,omitempty"`
	Detail  json.RawMessage `json:"detail,omitempty"`
	File    string          `json:"file"`
	Line    int             `json:"line"`
	Status  string          `json:"status"` // unknown until a runner reports; then pass, fail or skip
	Stale   bool            `json:"stale"`  // the result is of another graph than the one in the files now
	Result  *resultAnswer   `json:"result,omitempty"`
}

// resultAnswer is what the runner added to its status.
type resultAnswer struct {
	Detail   string `json:"detail,omitempty"`
	Measured string `json:"measured,omitempty"`
}

// resultsStale reports whether the loaded results are of another graph than
// the one the view was built from. With no results it is false.
func (v *sqliteView) resultsStale() (bool, error) {
	of, err := v.Meta("results_graph")
	if err != nil || of == "" {
		return false, err
	}
	now, err := v.Meta("built_hash")
	return of != now, err
}

func (v *sqliteView) evals(ending string) (any, error) {
	ref, err := v.resolve(ending)
	if err != nil {
		return nil, err
	}
	stale, err := v.resultsStale()
	if err != nil {
		return nil, err
	}
	rows, err := v.db.Query(`SELECT e.id, e.kind, e.text, e.subject, e.under, e.detail, e.file, e.line,
		COALESCE(r.status, ?), COALESCE(r.detail, ''), COALESCE(r.measured, ''), r.id IS NOT NULL
		FROM evals e LEFT JOIN results r ON r.id = e.id WHERE e.node = ? ORDER BY e.ord`, StatusUnknown, ref.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []evalAnswer{}
	for rows.Next() {
		var e evalAnswer
		var detail, rdetail, measured string
		var reported bool
		if err := rows.Scan(&e.ID, &e.Kind, &e.Text, &e.Subject, &e.Under, &detail, &e.File, &e.Line, &e.Status, &rdetail, &measured, &reported); err != nil {
			return nil, err
		}
		if detail != "" {
			e.Detail = json.RawMessage(detail)
		}
		e.Stale = reported && stale
		if rdetail != "" || measured != "" {
			e.Result = &resultAnswer{rdetail, measured}
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return struct {
		Node  Ref          `json:"node"`
		Evals []evalAnswer `json:"evals"`
	}{ref, list}, nil
}

// Counts is how many of a node's evals are in each state. A result that is
// stale counts as stale whatever it says, so it never makes a node pass.
// StaleFail is how many of the stale results said fail; they are in Stale too,
// and in no other count.
type Counts struct {
	Pass      int `json:"pass"`
	Fail      int `json:"fail"`
	Skip      int `json:"skip"`
	Stale     int `json:"stale"`
	StaleFail int `json:"stale_fail"`
	Unknown   int `json:"unknown"`
}

func (c Counts) total() int { return c.Pass + c.Fail + c.Skip + c.Stale + c.Unknown }

// byStatus lists the states that have any eval.
func (c Counts) byStatus() map[string]int {
	out := map[string]int{}
	for k, n := range map[string]int{StatusPass: c.Pass, StatusFail: c.Fail, StatusSkip: c.Skip, "stale": c.Stale, StatusUnknown: c.Unknown} {
		if n > 0 {
			out[k] = n
		}
	}
	return out
}

// rollups counts the evals of each node by state: of one node, or of every
// node when the argument is "".
func (v *sqliteView) rollups(node string) (map[string]Counts, error) {
	stale, err := v.resultsStale()
	if err != nil {
		return nil, err
	}
	rows, err := v.db.Query(`SELECT e.node, COALESCE(r.status, ?), r.id IS NOT NULL
		FROM evals e LEFT JOIN results r ON r.id = e.id WHERE ? = '' OR e.node = ?`, StatusUnknown, node, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Counts{}
	for rows.Next() {
		var id, status string
		var reported bool
		if err := rows.Scan(&id, &status, &reported); err != nil {
			return nil, err
		}
		c := out[id]
		switch {
		case reported && stale:
			c.Stale++
			if status == StatusFail {
				c.StaleFail++
			}
		case status == StatusPass:
			c.Pass++
		case status == StatusFail:
			c.Fail++
		case status == StatusSkip:
			c.Skip++
		default:
			c.Unknown++
		}
		out[id] = c
	}
	return out, rows.Err()
}

// nodeStatus is a node's roll-up: fail when any eval failed, pass when it has
// evals and every one passed, unknown otherwise.
type nodeStatus struct {
	Ref
	Status string `json:"status"`
	Total  int    `json:"total"`
	Counts Counts `json:"counts"`
}

func newNodeStatus(ref Ref, c Counts) nodeStatus {
	st := StatusUnknown
	switch {
	case c.Fail > 0:
		st = StatusFail
	case c.total() > 0 && c.Pass == c.total():
		st = StatusPass
	}
	return nodeStatus{ref, st, c.total(), c}
}

func (v *sqliteView) status(args []string) (any, error) {
	if len(args) == 1 {
		ref, err := v.resolve(args[0])
		if err != nil {
			return nil, err
		}
		counts, err := v.rollups(ref.ID)
		if err != nil {
			return nil, err
		}
		return newNodeStatus(ref, counts[ref.ID]), nil
	}
	refs, err := v.refs()
	if err != nil {
		return nil, err
	}
	counts, err := v.rollups("")
	if err != nil {
		return nil, err
	}
	out := []nodeStatus{}
	for _, r := range refs {
		out = append(out, newNodeStatus(r, counts[r.ID]))
	}
	return struct {
		Nodes []nodeStatus `json:"nodes"`
	}{out}, nil
}

type queueItem struct {
	Ref
	Status   string   `json:"status"`
	System   string   `json:"system,omitempty"`
	About    []string `json:"about"`
	Intent   string   `json:"intent,omitempty"`
	Undo     string   `json:"undo,omitempty"`
	MintedAt string   `json:"minted_at"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
}

// queue lists the open questions and open proposals, oldest first by the
// time in their IDs, of one system when a name is given. A record belongs
// to the system its file is of, or the system of a node it is about.
func (v *sqliteView) queue(args []string) (any, error) {
	system := ""
	if len(args) == 1 {
		ref, err := v.resolve(args[0])
		if err != nil {
			return nil, err
		}
		if ref.Kind != "system" {
			return nil, fail(ErrWrongKind, "%q is a %s; the queue is of a system", ref.Name, ref.Kind)
		}
		system = ref.Name
	}
	rows, err := v.db.Query(`SELECT n.id, n.short, n.kind, n.name, n.status, n.system, n.intent, n.undo, n.minted_ms, n.file, n.line
		FROM nodes n WHERE n.kind IN ('question', 'proposal') AND n.status = 'open'
		AND (? = '' OR n.system = ? OR EXISTS (SELECT 1 FROM edges e JOIN nodes t ON t.id = e.dst
			WHERE e.src = n.id AND e.rel = 'about' AND t.system = ?))
		ORDER BY n.minted_ms, substr(n.id, instr(n.id, '-') + 1), n.id`, system, system, system)
	if err != nil {
		return nil, err
	}
	var items []queueItem
	for rows.Next() {
		var q queueItem
		var minted int64
		if err := rows.Scan(&q.ID, &q.Short, &q.Kind, &q.Name, &q.Status, &q.System, &q.Intent, &q.Undo, &minted, &q.File, &q.Line); err != nil {
			rows.Close()
			return nil, err
		}
		q.MintedAt = mintedAt(minted)
		items = append(items, q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out := []queueItem{}
	for _, q := range items {
		abouts, err := v.db.Query(`SELECT t.name FROM edges e JOIN nodes t ON t.id = e.dst WHERE e.src = ? AND e.rel = 'about' ORDER BY e.ord`, q.ID)
		if err != nil {
			return nil, err
		}
		q.About = []string{}
		for abouts.Next() {
			var name string
			if err := abouts.Scan(&name); err != nil {
				abouts.Close()
				return nil, err
			}
			q.About = append(q.About, name)
		}
		abouts.Close()
		out = append(out, q)
	}
	return struct {
		System string      `json:"system,omitempty"`
		Queue  []queueItem `json:"queue"`
	}{system, out}, nil
}

type inboxDrop struct {
	Ref
	Status   string      `json:"status"`
	Lines    int         `json:"lines"`
	Unplaced []arch.Span `json:"unplaced,omitempty"`
	MintedAt string      `json:"minted_at"`
	File     string      `json:"file"`
}

// inbox lists the drops, oldest first by the time in their IDs, whatever their
// status.
func (v *sqliteView) inbox() (any, error) {
	rows, err := v.db.Query(`SELECT n.id, n.short, n.kind, n.name, n.status, n.text, n.minted_ms, n.file, d.unplaced FROM nodes n JOIN drops d ON d.id = n.id
		WHERE n.kind = ? ORDER BY n.minted_ms, n.id`, arch.DropKind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []inboxDrop{}
	for rows.Next() {
		var d inboxDrop
		var text, unplaced string
		var minted int64
		if err := rows.Scan(&d.ID, &d.Short, &d.Kind, &d.Name, &d.Status, &text, &minted, &d.File, &unplaced); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(unplaced), &d.Unplaced); err != nil {
			return nil, err
		}
		d.Lines, d.MintedAt = strings.Count(text, "\n")+1, mintedAt(minted)
		out = append(out, d)
	}
	return struct {
		Inbox []inboxDrop `json:"inbox"`
	}{out}, rows.Err()
}

type aboutNode struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Intent string `json:"intent,omitempty"`
}

type recordAnswer struct {
	Ref
	Status    string      `json:"status"`
	Undo      string      `json:"undo,omitempty"`
	Text      string      `json:"text"`
	Options   []string    `json:"options"`
	Recommend string      `json:"recommend,omitempty"`
	Answer    string      `json:"answer,omitempty"`
	About     []aboutNode `json:"about"`
	Decisions []string    `json:"decisions,omitempty"`
	Notes     string      `json:"notes,omitempty"`
	Change    *ChangeRow  `json:"change,omitempty"`
	MintedAt  string      `json:"minted_at"`
	Hash      string      `json:"hash"`
}

// A bindingDecision is an accepted decision that binds the answer to a record.
type bindingDecision struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Intent string   `json:"intent,omitempty"`
	Text   string   `json:"text"`
	About  []string `json:"about"`
}

// proposalOptions are the answers a person can give a proposal, which states
// none of its own.
var proposalOptions = []string{"Accept the proposal.", "Reject the proposal."}

// record answers with a record as a person decides on it: its text, its
// options, the nodes it is about and the decisions that bind its answer. With
// no ending it lists every open question and open proposal, in the order of the
// queue, but for a proposal that holds a change set: that is judged by its
// difference and what it touches, one at a time. A decision that binds several
// records is given once.
func (v *sqliteView) record(args []string) (any, error) {
	where, param := `n.kind IN ('question', 'proposal') AND n.status = 'open' AND r.change = 'null' AND ? = ''`, ""
	if len(args) == 1 {
		ref, err := v.resolve(args[0])
		if err != nil {
			return nil, err
		}
		where, param = `n.id = ?`, ref.ID
	}
	rows, err := v.db.Query(`SELECT n.id, n.short, n.kind, n.name, n.status, n.undo, n.text, n.minted_ms,
		r.options, r.recommend, r.answer, r.decisions, r.hash, r.notes, r.change FROM nodes n JOIN records r ON r.id = n.id WHERE `+where+`
		ORDER BY n.minted_ms, substr(n.id, instr(n.id, '-') + 1), n.id`, param)
	if err != nil {
		return nil, err
	}
	out := []recordAnswer{}
	for rows.Next() {
		var a recordAnswer
		var minted int64
		var options, decisions, change string
		if err := rows.Scan(&a.ID, &a.Short, &a.Kind, &a.Name, &a.Status, &a.Undo, &a.Text, &minted,
			&options, &a.Recommend, &a.Answer, &decisions, &a.Hash, &a.Notes, &change); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(options), &a.Options); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(decisions), &a.Decisions); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(change), &a.Change); err != nil {
			rows.Close()
			return nil, err
		}
		if a.Kind == "proposal" {
			a.Options = proposalOptions
		}
		a.MintedAt = mintedAt(minted)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(args) == 1 && len(out) == 0 {
		return nil, fail(ErrWrongKind, "%q is not a record a person decides on: only a decision, a proposal or a question is", args[0])
	}
	for i := range out {
		if out[i].About, err = v.aboutNodes(out[i].ID); err != nil {
			return nil, err
		}
	}
	decisions, err := v.bindingDecisions(out)
	if err != nil {
		return nil, err
	}
	return struct {
		Records   []recordAnswer    `json:"records"`
		Decisions []bindingDecision `json:"decisions,omitempty"`
	}{out, decisions}, nil
}

// bindingDecisions reads the decisions the records name, each once, oldest first.
func (v *sqliteView) bindingDecisions(records []recordAnswer) ([]bindingDecision, error) {
	named := map[string]bool{}
	for _, r := range records {
		for _, id := range r.Decisions {
			named[id] = true
		}
	}
	if len(named) == 0 {
		return nil, nil
	}
	rows, err := v.db.Query(`SELECT id, name, intent, text FROM nodes WHERE kind = 'decision'
		ORDER BY minted_ms, substr(id, instr(id, '-') + 1), id`)
	if err != nil {
		return nil, err
	}
	var out []bindingDecision
	for rows.Next() {
		var d bindingDecision
		if err := rows.Scan(&d.ID, &d.Name, &d.Intent, &d.Text); err != nil {
			rows.Close()
			return nil, err
		}
		if named[d.ID] {
			out = append(out, d)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		nodes, err := v.aboutNodes(out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].About = []string{}
		for _, n := range nodes {
			out[i].About = append(out[i].About, n.Name)
		}
	}
	return out, nil
}

func (v *sqliteView) aboutNodes(id string) ([]aboutNode, error) {
	rows, err := v.db.Query(`SELECT t.id, t.name, t.kind, t.intent FROM edges e JOIN nodes t ON t.id = e.dst
		WHERE e.src = ? AND e.rel = 'about' ORDER BY e.ord`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []aboutNode{}
	for rows.Next() {
		var a aboutNode
		if err := rows.Scan(&a.ID, &a.Name, &a.Kind, &a.Intent); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

type gapAnswer struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (v *sqliteView) gaps() (any, error) {
	rows, err := v.db.Query(`SELECT file, line, col, code, msg FROM gaps ORDER BY file, line, col, code, ord`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []gapAnswer{}
	for rows.Next() {
		var g gapAnswer
		if err := rows.Scan(&g.File, &g.Line, &g.Col, &g.Code, &g.Message); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return struct {
		Gaps []gapAnswer `json:"gaps"`
	}{out}, rows.Err()
}

// shape lists the shape rows of the whole graph, in the format of the gaps.
func (v *sqliteView) shape() (any, error) {
	rows, err := v.db.Query(`SELECT file, line, col, code, msg FROM shape ORDER BY file, line, col, code, ord`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []gapAnswer{}
	for rows.Next() {
		var g gapAnswer
		if err := rows.Scan(&g.File, &g.Line, &g.Col, &g.Code, &g.Message); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return struct {
		Shape []gapAnswer `json:"shape"`
	}{out}, rows.Err()
}
