package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/ncruces/go-sqlite3/driver" // the SQLite driver; only this package imports it
)

const viewSchema = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE nodes (
	id        TEXT PRIMARY KEY,
	short     TEXT NOT NULL,
	kind      TEXT NOT NULL,
	name      TEXT NOT NULL UNIQUE,
	parent    TEXT NOT NULL,
	system    TEXT NOT NULL,
	file      TEXT NOT NULL,
	line      INTEGER NOT NULL,
	col       INTEGER NOT NULL,
	ord       INTEGER NOT NULL,
	intent    TEXT NOT NULL,
	text      TEXT NOT NULL,
	audience  TEXT NOT NULL,
	class     TEXT NOT NULL,
	state     TEXT NOT NULL,
	flagged   INTEGER NOT NULL,
	pattern   TEXT NOT NULL,
	version   TEXT NOT NULL,
	status    TEXT NOT NULL,
	undo      TEXT NOT NULL,
	minted_ms INTEGER NOT NULL
);
CREATE TABLE edges (
	src        TEXT NOT NULL,
	dst        TEXT NOT NULL,
	rel        TEXT NOT NULL,
	ord        INTEGER NOT NULL,
	uses       TEXT NOT NULL,
	superseded INTEGER NOT NULL,
	PRIMARY KEY (src, ord)
);
CREATE INDEX edges_dst ON edges (dst, rel);
CREATE TABLE exposes (
	node     TEXT NOT NULL,
	ord      INTEGER NOT NULL,
	name     TEXT NOT NULL,
	promises TEXT NOT NULL,
	budgets  TEXT NOT NULL,
	takes    TEXT NOT NULL,
	gives    TEXT NOT NULL,
	fails    TEXT NOT NULL,
	PRIMARY KEY (node, ord)
);
CREATE TABLE evals (
	id      TEXT PRIMARY KEY,
	node    TEXT NOT NULL,
	ord     INTEGER NOT NULL,
	kind    TEXT NOT NULL,
	text    TEXT NOT NULL,
	subject TEXT NOT NULL,
	under   TEXT NOT NULL,
	detail  TEXT NOT NULL,
	file    TEXT NOT NULL,
	line    INTEGER NOT NULL,
	col     INTEGER NOT NULL,
	status  TEXT NOT NULL
);
CREATE INDEX evals_node ON evals (node, ord);
CREATE TABLE results (
	id       TEXT PRIMARY KEY,
	status   TEXT NOT NULL,
	detail   TEXT NOT NULL,
	measured TEXT NOT NULL
);
CREATE TABLE drops (
	id       TEXT PRIMARY KEY,
	unplaced TEXT NOT NULL -- JSON
);
CREATE TABLE records (
	id        TEXT PRIMARY KEY,
	options   TEXT NOT NULL,
	recommend TEXT NOT NULL,
	answer    TEXT NOT NULL,
	decisions TEXT NOT NULL,
	hash      TEXT NOT NULL,
	notes     TEXT NOT NULL,
	change    TEXT NOT NULL -- JSON, or null
);
CREATE TABLE gaps (
	ord  INTEGER PRIMARY KEY,
	file TEXT NOT NULL,
	line INTEGER NOT NULL,
	col  INTEGER NOT NULL,
	code TEXT NOT NULL,
	msg  TEXT NOT NULL
);
CREATE TABLE shape (
	ord  INTEGER PRIMARY KEY,
	file TEXT NOT NULL,
	line INTEGER NOT NULL,
	col  INTEGER NOT NULL,
	code TEXT NOT NULL,
	msg  TEXT NOT NULL
);
`

// BuildView writes the view of a snapshot to path, replacing any file there.
// It writes a new file of its own beside path and renames it into place, so a
// reader sees the old view or the new, never half of one, and two builds at
// once do not write to one file.
func BuildView(path string, s Snapshot) error { return BuildViewWith(path, s, nil) }

// BuildViewWith is BuildView with the results of a runner loaded into the
// new view in the same step. Results that name no eval of the snapshot are
// left out. With nil results, every eval is unknown.
func BuildViewWith(path string, s Snapshot, r *Results) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".building-*")
	if err != nil {
		return fmt.Errorf("build the view: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := errors.Join(f.Chmod(0o644), f.Close()); err != nil {
		return fmt.Errorf("build the view: %w", err)
	}
	db, err := openDB(tmp)
	if err != nil {
		return err
	}
	if err = fill(db, s, r); err != nil {
		db.Close()
		return fmt.Errorf("build the view: %w", err)
	}
	if err = db.Close(); err != nil {
		return fmt.Errorf("build the view: %w", err)
	}
	if err = os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// js is a list as the JSON text that a column holds; a missing list is [].
func js(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func list(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func fill(db *sql.DB, s Snapshot, r *Results) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(viewSchema); err != nil {
		return err
	}
	for _, kv := range [][2]string{{"schema", SchemaVersion}, {"graph_hash", s.Hash}, {"built_hash", s.Built}} {
		if _, err := tx.Exec(`INSERT INTO meta VALUES (?, ?)`, kv[0], kv[1]); err != nil {
			return err
		}
	}
	for _, n := range s.Nodes {
		_, err := tx.Exec(`INSERT INTO nodes VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			n.ID, n.Short, n.Kind, n.Name, n.Parent, n.System, n.File, n.Line, n.Col, n.Ord,
			n.Intent, n.Text, n.Audience, n.Class, n.State, b2i(n.Flagged), n.Pattern, n.Version,
			n.Status, n.Undo, n.MintedMS)
		if err != nil {
			return fmt.Errorf("node %s: %w", n.Name, err)
		}
	}
	for _, d := range s.Drops {
		if _, err := tx.Exec(`INSERT INTO drops VALUES (?,?)`, d.ID, js(d.Unplaced)); err != nil {
			return fmt.Errorf("drop %s: %w", d.ID, err)
		}
	}
	for _, r := range s.Records {
		if _, err := tx.Exec(`INSERT INTO records VALUES (?,?,?,?,?,?,?,?)`, r.ID, js(list(r.Options)), r.Recommend, r.Answer, js(list(r.Decisions)), r.Hash, r.Notes, js(r.Change)); err != nil {
			return fmt.Errorf("record %s: %w", r.ID, err)
		}
	}
	for _, e := range s.Edges {
		uses := e.Uses
		if uses == nil {
			uses = []Use{}
		}
		if _, err := tx.Exec(`INSERT INTO edges VALUES (?,?,?,?,?,?)`, e.Src, e.Dst, e.Rel, e.Ord, js(uses), b2i(e.Superseded)); err != nil {
			return fmt.Errorf("edge of %s: %w", e.Src, err)
		}
	}
	for _, x := range s.Exposes {
		budgets := x.Budgets
		if budgets == nil {
			budgets = []Budget{}
		}
		if _, err := tx.Exec(`INSERT INTO exposes VALUES (?,?,?,?,?,?,?,?)`, x.Node, x.Ord, x.Name,
			js(list(x.Promises)), js(budgets), js(list(x.Takes)), js(list(x.Gives)), js(list(x.Fails))); err != nil {
			return fmt.Errorf("exposes %s: %w", x.Name, err)
		}
	}
	for _, e := range s.Evals {
		if _, err := tx.Exec(`INSERT INTO evals VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, e.ID, e.Node, e.Ord, e.Kind, e.Text,
			e.Subject, e.Under, e.Detail, e.File, e.Line, e.Col, e.Status); err != nil {
			return fmt.Errorf("eval %s: %w", e.ID, err)
		}
	}
	for _, g := range s.Gaps {
		if _, err := tx.Exec(`INSERT INTO gaps VALUES (?,?,?,?,?,?)`, g.Ord, g.File, g.Line, g.Col, g.Code, g.Msg); err != nil {
			return err
		}
	}
	for _, g := range s.Shape {
		if _, err := tx.Exec(`INSERT INTO shape VALUES (?,?,?,?,?,?)`, g.Ord, g.File, g.Line, g.Col, g.Code, g.Msg); err != nil {
			return err
		}
	}
	if r != nil {
		known := map[string]bool{}
		for _, e := range s.Evals {
			known[e.ID] = true
		}
		for _, kv := range [][2]string{{"results_graph", r.Graph}, {"results_runner", r.Runner}} {
			if _, err := tx.Exec(`INSERT INTO meta VALUES (?, ?)`, kv[0], kv[1]); err != nil {
				return err
			}
		}
		for _, x := range r.Results {
			if !known[x.ID] {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO results VALUES (?,?,?,?)`, x.ID, x.Status, x.Detail, x.Measured); err != nil {
				return fmt.Errorf("result %s: %w", x.ID, err)
			}
		}
	}
	return tx.Commit()
}

type sqliteView struct{ db *sql.DB }

// OpenView opens the view at path. It reports ErrNoSuchView when there is no
// such file, and never creates one.
func OpenView(path string) (View, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoSuchView
	}
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	return &sqliteView{db}, nil
}

// Current reports whether the view at path exists, is of this schema and
// was built from files with the given hash.
func Current(path, hash string) bool {
	v, err := OpenView(path)
	if err != nil {
		return false
	}
	defer v.Close()
	schema, _ := v.Meta("schema")
	built, _ := v.Meta("graph_hash")
	return schema == SchemaVersion && built == hash
}

func (v *sqliteView) Close() error { return v.db.Close() }

func (v *sqliteView) Meta(key string) (string, error) {
	var val string
	err := v.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}
