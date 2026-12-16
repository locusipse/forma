package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const notesSchema = `
CREATE TABLE IF NOT EXISTS notes (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	node     TEXT NOT NULL,
	text     TEXT NOT NULL,
	at       TEXT NOT NULL,
	orphaned INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS notes_node ON notes (node);
`

type sqliteNotes struct{ db *sql.DB }

// OpenNotes opens the notes database at path, creating it and its folder
// when they are missing.
func OpenNotes(path string) (Notes, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(notesSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &sqliteNotes{db}, nil
}

func (n *sqliteNotes) Close() error { return n.db.Close() }

func (n *sqliteNotes) Add(node, text string, at time.Time) (Note, error) {
	note := Note{Node: node, Text: text, At: at.UTC().Format("2006-01-02T15:04:05.000Z")}
	res, err := n.db.Exec(`INSERT INTO notes (node, text, at) VALUES (?, ?, ?)`, node, text, note.At)
	if err != nil {
		return Note{}, err
	}
	note.ID, err = res.LastInsertId()
	return note, err
}

func (n *sqliteNotes) Reconcile(live map[string]bool) error {
	tx, err := n.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id, node, orphaned FROM notes`)
	if err != nil {
		return err
	}
	type change struct {
		id       int64
		orphaned int
	}
	var changes []change
	for rows.Next() {
		var id int64
		var node string
		var orphaned int
		if err := rows.Scan(&id, &node, &orphaned); err != nil {
			rows.Close()
			return err
		}
		if want := b2i(!live[node]); want != orphaned {
			changes = append(changes, change{id, want})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, c := range changes {
		if _, err := tx.Exec(`UPDATE notes SET orphaned = ? WHERE id = ?`, c.orphaned, c.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (n *sqliteNotes) List(node string) ([]Note, error) {
	rows, err := n.db.Query(`SELECT id, node, text, at, orphaned FROM notes WHERE ? = '' OR node = ? ORDER BY at, id`, node, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var note Note
		var orphaned int
		if err := rows.Scan(&note.ID, &note.Node, &note.Text, &note.At, &orphaned); err != nil {
			return nil, err
		}
		note.Orphaned = orphaned == 1
		out = append(out, note)
	}
	return out, rows.Err()
}
