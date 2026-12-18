package cli

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

// The kinds of change a row of forma record --since reports.
const (
	recordChanged = "changed"
	recordAdded   = "added"
	recordRemoved = "removed"
)

// A recordRow is one record whose status differs between the graph at a
// commit and the graph in the working tree. Old is empty for a record added
// since, New for one removed.
type recordRow struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Change string `json:"change"`
	Old    string `json:"old,omitempty"`
	New    string `json:"new,omitempty"`
}

// recordsSinceReport is what --json writes.
type recordsSinceReport struct {
	Version int         `json:"version"`
	Since   string      `json:"since"`  // the commit as it was named
	Commit  string      `json:"commit"` // the commit it names, in full
	Records []recordRow `json:"records"`
}

// listRecordsSince writes the records whose status changed since the commit.
// It reads the old graph from git and the new one from the working tree, and
// writes no file of the project.
func listRecordsSince(root, since string, asJSON bool, out, errw io.Writer) int {
	graphDir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	tmp, err := os.MkdirTemp("", "forma-since-")
	if err != nil {
		return fail(errw, err)
	}
	defer os.RemoveAll(tmp)
	oldDir, commit, code, ok := graphAtCommit(graphDir, since, tmp, errw)
	if !ok {
		return code
	}
	cur, code, ok := loadGraphForRecords(graphDir, "the graph in "+graphDir, errw)
	if !ok {
		return code
	}
	var prev *arch.Graph
	if oldDir != "" {
		prev, code, ok = loadGraphForRecords(oldDir, "the graph at "+since, errw)
		if !ok {
			return code
		}
	}
	rows := compareRecords(prev, cur)
	if asJSON {
		b, err := json.MarshalIndent(recordsSinceReport{Version: 1, Since: since, Commit: commit, Records: rows}, "", "  ")
		if err != nil {
			return fail(errw, err)
		}
		fmt.Fprintf(out, "%s\n", b)
		return ExitOK
	}
	if len(rows) == 0 {
		fmt.Fprintf(out, "no record changed status since %s\n", since)
		return ExitOK
	}
	for _, r := range rows {
		what := r.Old + " -> " + r.New
		switch r.Change {
		case recordAdded:
			what = "added: " + r.New
		case recordRemoved:
			what = "removed: " + r.Old
		}
		fmt.Fprintf(out, "%s  %s  %s\n", r.ID, r.Name, what)
	}
	return ExitOK
}

// loadGraphForRecords reads a graph for its records, whatever its lint state:
// a dangling reference or a missing field does not stop the comparison. It
// stops at a graph whose node files cannot be read, which would leave records
// out without saying so (a manifest that does not parse or break the schema,
// a folder not named by its ID), and says which graph it is.
func loadGraphForRecords(dir, which string, errw io.Writer) (*arch.Graph, int, bool) {
	_, unread, err := arch.ReadNodeFolders(dir)
	if err != nil {
		return nil, fail(errw, fmt.Errorf("%s: %w", which, err)), false
	}
	if hasErrors(unread) {
		refused := &lintErrors{problems: unread}
		for _, p := range unread {
			if p.Severity == diag.Error {
				refused.errors++
			} else {
				refused.warnings++
			}
		}
		refused.report(errw, "the records are not compared ("+which+" cannot be read)")
		return nil, ExitProblems, false
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		return nil, fail(errw, fmt.Errorf("%s: %w", which, err)), false
	}
	return g, ExitOK, true
}

// compareRecords lists the records that differ in status between prev (nil
// when the graph did not exist) and cur, in the order of a graph. A record
// whose name changed but not its status is not listed.
func compareRecords(prev, cur *arch.Graph) []recordRow {
	records := func(g *arch.Graph) map[string]*arch.Node {
		m := map[string]*arch.Node{}
		if g != nil {
			for _, n := range g.Nodes {
				if n.IsRecord() {
					m[n.ID] = n
				}
			}
		}
		return m
	}
	was, now := records(prev), records(cur)
	var nodes []*arch.Node
	for id, n := range now {
		if w, ok := was[id]; !ok || w.Manifest.Status != n.Manifest.Status {
			nodes = append(nodes, n)
		}
	}
	for id, n := range was {
		if _, ok := now[id]; !ok {
			nodes = append(nodes, n)
		}
	}
	arch.SortMinted(nodes)
	rows := make([]recordRow, 0, len(nodes))
	for _, n := range nodes {
		row := recordRow{ID: n.ID, Kind: n.Kind, Name: n.Path}
		w, hadIt := was[n.ID]
		_, hasIt := now[n.ID]
		switch {
		case !hadIt:
			row.Change, row.New = recordAdded, n.Manifest.Status
		case !hasIt:
			row.Change, row.Old = recordRemoved, n.Manifest.Status
		default:
			row.Change, row.Old, row.New = recordChanged, w.Manifest.Status, n.Manifest.Status
		}
		rows = append(rows, row)
	}
	return rows
}

// graphAtCommit writes the graph folder as git holds it at the commit under
// tmp and returns the folder written, which is empty when the graph did not
// exist at the commit, and the full hash of the commit.
func graphAtCommit(graphDir, since, tmp string, errw io.Writer) (string, string, int, bool) {
	fail := func(err error) (string, string, int, bool) {
		fmt.Fprintln(errw, "forma:", err)
		return "", "", ExitUsage, false
	}
	abs, err := filepath.Abs(graphDir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return fail(err)
	}
	top, err := git(abs, "rev-parse", "--show-toplevel")
	if err != nil {
		var missing *exec.Error
		if errors.As(err, &missing) {
			return fail(errors.New("git is not installed or not on the PATH, and --since reads the old graph with it"))
		}
		return fail(fmt.Errorf("%s is not inside a git repository, so there is no graph at %s to read", graphDir, since))
	}
	top, err = filepath.EvalSymlinks(strings.TrimSpace(top))
	if err != nil {
		return fail(err)
	}
	if strings.HasPrefix(since, "-") {
		return fail(fmt.Errorf("git does not know the commit %q", since))
	}
	hash, err := git(top, "rev-parse", "--verify", "--quiet", since+"^{commit}")
	if err != nil {
		return fail(fmt.Errorf("git does not know the commit %q in %s", since, top))
	}
	hash = strings.TrimSpace(hash)
	rel, err := filepath.Rel(top, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fail(fmt.Errorf("%s is not inside the repository %s", graphDir, top))
	}
	rel = filepath.ToSlash(rel)
	spec := hash + ":" + rel
	if rel == "." {
		spec = hash + ":"
	}
	if _, err := git(top, "cat-file", "-e", spec); err != nil {
		return "", hash, ExitOK, true // the graph did not exist yet: every record is new
	}
	archive, err := gitBytes(top, "archive", "--format=tar", hash, "--", rel)
	if err != nil {
		return fail(fmt.Errorf("reading %s at %s: %w", rel, since, err))
	}
	if err := untar(archive, tmp); err != nil {
		return fail(err)
	}
	return filepath.Join(tmp, filepath.FromSlash(rel)), hash, ExitOK, true
}

// git runs git in dir and returns its output.
func git(dir string, args ...string) (string, error) {
	b, err := gitBytes(dir, args...)
	return string(b), err
}

func gitBytes(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, errors.New(msg)
		}
	}
	return b, err
}

// untar writes the regular files of a tar archive under dir. A link, or a
// path that would leave dir, is skipped.
func untar(archive []byte, dir string) error {
	tr := tar.NewReader(bytes.NewReader(archive))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !filepath.IsLocal(h.Name) {
			continue
		}
		to := filepath.Join(dir, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return err
		}
	}
}
