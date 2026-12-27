// Package store is the one place that reaches the two databases of a graph:
// the view, a derived SQLite file that answers a fixed set of named queries,
// and the notes, a second SQLite file that holds what people wrote about
// nodes. It is the only package that imports the SQLite driver. The rest of
// the program, and later the viewer through the program, use the interfaces
// below, so another database could stand behind them.
//
// The view is built from the graph and the last results file a runner wrote,
// and holds nothing else: deleting it and building it again from the same
// files gives the same answers to the same queries. The results are kept
// beside it as a file (ResultsFile) so that a rebuild loads them again. The
// notes are not derived and are never rebuilt.
package store

import (
	"errors"
	"fmt"
	"time"
)

// SchemaVersion changes whenever the tables of the view or the answers of a
// query change shape, or a hash it keeps is taken
// another way. A view built under another version is rebuilt.
const SchemaVersion = "8"

// Folder is the name of the folder beside graph/ that holds both databases.
const Folder = ".forma"

// The file names inside Folder.
const (
	ViewFile  = "view.sqlite"
	NotesFile = "notes.sqlite"
)

// The errors a query reports. Anything else is a failure of the database.
var (
	ErrUsage      = errors.New("bad query")              // unknown query name, wrong number of arguments
	ErrNotFound   = errors.New("no such node")           // an ending that names no node, or more than one
	ErrWrongKind  = errors.New("node of the wrong kind") // a thread of a component, dependents of a feature
	ErrNoSuchView = errors.New("no view")                // the view file does not exist
)

// A View answers the named queries of the graph it was built from.
type View interface {
	// Query runs one of Queries with its arguments and returns the answer
	// as indented JSON ending in a newline. The same view and the same
	// arguments always give the same bytes.
	Query(name string, args ...string) ([]byte, error)
	// Meta returns a value recorded when the view was built, or "".
	Meta(key string) (string, error)
	Close() error
}

// A Note is one annotation of a node.
type Note struct {
	ID       int64  `json:"id"`
	Node     string `json:"node"` // the node's full ID
	Text     string `json:"text"`
	At       string `json:"at"`       // UTC, RFC 3339 with milliseconds
	Orphaned bool   `json:"orphaned"` // the node is no longer in the graph
}

// Notes holds the annotations, keyed by the full ID of a node.
type Notes interface {
	// Add records a note on a node.
	Add(node, text string, at time.Time) (Note, error)
	// Reconcile sets the orphaned flag of every note: set when the note's
	// node is not in live, cleared when it is. It deletes nothing.
	Reconcile(live map[string]bool) error
	// List returns the notes of one node, or every note when node is "", in
	// the order they were written.
	List(node string) ([]Note, error)
	Close() error
}

// A QuerySpec describes one named query for help and for checking arguments.
type QuerySpec struct {
	Name    string
	Args    string // the usage of its arguments, such as "<ending>"
	Summary string
	min     int
	max     int
}

// Queries is the fixed set of named queries, in the order they are listed.
var Queries = []QuerySpec{
	{"node", "<ending>", "one node: its fields, children, and counts of its edges and evals", 1, 1},
	{"neighbours", "<ending>", "the nodes it requires and the nodes that require it", 1, 1},
	{"closure", "<ending>", "everything it requires, directly or not, with the depth", 1, 1},
	{"thread", "<feature-ending>", "every component a feature lands on, with the depth", 1, 1},
	{"dependents", "<component-ending>", "every feature that lands on a component, with the depth", 1, 1},
	{"evals", "<ending>", "the accept lines, invariants, promises, budgets and contracts of a node and their status", 1, 1},
	{"status", "[ending]", "a node's roll-up of its evals' results (pass, fail or unknown), or every node's", 0, 1},
	{"queue", "[system]", "open questions and open proposals, oldest first", 0, 1},
	{"record", "[ending]", "one record as a person decides on it, with its text, options and the nodes it is about, or every open question and proposal, oldest first", 0, 1},
	{"inbox", "", "every drop with its status, oldest first", 0, 0},
	{"gaps", "", "the warnings of lint as rows", 0, 0},
	{"shape", "", "the whole graph's shape as rows: orphan, unlanded, cross-system and hub", 0, 0},
}

// QuerySpecOf finds a query by name.
func QuerySpecOf(name string) (QuerySpec, bool) {
	for _, q := range Queries {
		if q.Name == name {
			return q, true
		}
	}
	return QuerySpec{}, false
}

// queryError is an error that says its own text and is one of the errors above.
type queryError struct {
	kind error
	msg  string
}

func (e *queryError) Error() string        { return e.msg }
func (e *queryError) Is(target error) bool { return target == e.kind }

func fail(kind error, format string, args ...any) error {
	return &queryError{kind, fmt.Sprintf(format, args...)}
}
