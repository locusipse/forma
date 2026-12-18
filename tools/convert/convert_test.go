package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

// The graphs and the answers that the forma program gave to a set of queries
// while it still read KDL (testdata/golden). The test converts each graph
// and asks the program of this repository the same queries of the converted
// folders. The answers are the same but for what the form itself changes,
// which is listed in normalize and nothing else.

var (
	buildOnce sync.Once
	formaBin  string
	buildErr  error
)

// forma builds the program once for the whole test run.
func forma(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "forma-convert-test")
		if err != nil {
			buildErr = err
			return
		}
		formaBin = filepath.Join(dir, "forma")
		cmd := exec.Command("go", "build", "-o", formaBin, "./cmd/forma")
		cmd.Dir = filepath.Join("..", "..")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("build forma: %v\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return formaBin
}

type golden struct {
	Args []string        `json:"args"`
	Out  json.RawMessage `json:"out"`
	Exit int             `json:"exit"`
}

func run(t *testing.T, bin string, args ...string) ([]byte, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	if code != 0 && stdout.Len() == 0 {
		t.Logf("%v: %s", args, stderr.String())
	}
	return stdout.Bytes(), code
}

// differences counts what normalize took out of an answer, to show that each
// expected difference does occur.
type differences struct {
	positions, productRows, productParents, listOrder int
}

// normalize leaves out the four things that differ between the view of the
// KDL and the view of the folders, and only these:
//
//  1. where a node is written (file, line and col): a KDL file and a line, or
//     a node.json;
//  2. the product node, a node the KDL had no line for: its row, wherever a
//     list of every node names it;
//  3. the parent of what stands at the top of the graph (a system, an outside
//     node, a record written in the atlas): none in the KDL, the product now;
//  4. the order of a list of rows (the children of a node, the evals of a
//     node, the gaps, which the view orders by where they are written): the KDL gave the order the nodes and lines were written in, the
//     folder gives the order the nodes were minted in and its manifest has
//     (the invariants, the accept entries, then the exposures). A list is
//     compared by the ID of its rows, so the same rows are there whatever
//     the order.
func normalize(v any, product string, d *differences) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			switch {
			case k == "file" || k == "line" || k == "col":
				d.positions++
				continue
			case k == "parent" && (e == product || isProductRef(e, product)):
				d.productParents++
				out[k] = nil
				continue
			}
			out[k] = normalize(e, product, d)
		}
		return out
	case []any:
		out := []any{}
		for _, e := range x {
			if m, ok := e.(map[string]any); ok && m["id"] == product {
				d.productRows++
				continue
			}
			out = append(out, normalize(e, product, d))
		}
		if rowList(out) {
			sorted := sort.SliceIsSorted(out, func(i, j int) bool { return rowID(out[i]) < rowID(out[j]) })
			sort.SliceStable(out, func(i, j int) bool { return rowID(out[i]) < rowID(out[j]) })
			if !sorted {
				d.listOrder++
			}
		}
		return out
	}
	return v
}

// isProductRef reports whether v is a reference, an object with an id, to the
// product node.
func isProductRef(v any, product string) bool {
	m, ok := v.(map[string]any)
	return ok && m["id"] == product
}

// rowID is what a row is told apart by: its ID, or for a gap or a shape row,
// which has none, its code and message.
func rowID(v any) string {
	m, _ := v.(map[string]any)
	if id, _ := m["id"].(string); id != "" {
		return id
	}
	code, _ := m["code"].(string)
	msg, _ := m["message"].(string)
	if code == "" || msg == "" {
		return ""
	}
	return code + "\x00" + msg
}

// rowList reports whether every element of a list is a row: an object with
// an ID, or a gap or shape row with a code and a message.
func rowList(list []any) bool {
	if len(list) < 2 {
		return false
	}
	for _, e := range list {
		if m, ok := e.(map[string]any); !ok || rowID(m) == "" {
			return false
		}
	}
	return true
}

func productID(t *testing.T, graph string) string {
	t.Helper()
	entries, err := os.ReadDir(graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "PROD-") {
			return e.Name()
		}
	}
	t.Fatalf("no product node in %s", graph)
	return ""
}

func TestConvertedGraphAnswersTheSameQueries(t *testing.T) {
	bin := forma(t)
	for _, name := range []string{"game-engine", "lending-desk", "bookshop-planted", "tic-tac-toe-planted"} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			graph := filepath.Join(project, "graph")
			copyDir(t, filepath.Join("testdata", name, "graph"), graph)
			res, err := ConvertGraph(graph, Options{Product: name})
			if err != nil {
				t.Fatal(err)
			}
			if err := write(graph, res.Files); err != nil {
				t.Fatal(err)
			}
			for _, f := range res.Source {
				if err := os.Remove(filepath.Join(graph, f)); err != nil {
					t.Fatal(err)
				}
			}
			if out, code := run(t, bin, "lint", project); code != 0 {
				t.Fatalf("the converted graph does not lint (exit %d):\n%s", code, out)
			}
			product := productID(t, graph)

			var want []golden
			b, err := os.ReadFile(filepath.Join("testdata", "golden", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(b, &want); err != nil {
				t.Fatal(err)
			}
			var d differences
			ok := 0
			for _, w := range want {
				got, code := run(t, bin, append([]string{"query", project}, w.Args...)...)
				if code != w.Exit {
					t.Errorf("query %v: exit %d, was %d", w.Args, code, w.Exit)
					continue
				}
				if w.Exit != 0 {
					continue
				}
				var a, g any
				if err := json.Unmarshal(w.Out, &a); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(got, &g); err != nil {
					t.Fatalf("query %v: %v\n%s", w.Args, err, got)
				}
				// the answer of the KDL has none of the three differences
				var none differences
				a = normalize(a, product, &none)
				if none.productRows+none.productParents != 0 {
					t.Fatalf("the product is in an answer of the KDL: %v", w.Args)
				}
				g = normalize(g, product, &d)
				if !reflect.DeepEqual(a, g) {
					ja, _ := json.MarshalIndent(a, "", " ")
					jg, _ := json.MarshalIndent(g, "", " ")
					t.Errorf("query %v differs\nKDL:\n%s\nfolders:\n%s", w.Args, ja, jg)
					continue
				}
				ok++
			}
			if ok == 0 {
				t.Fatal("no query was compared")
			}
			// the listed differences do occur: nothing else was left out
			if d.productRows == 0 || d.productParents == 0 || d.positions == 0 {
				t.Errorf("an expected difference never occurred: %+v", d)
			}
			t.Logf("%d queries answer the same; left out: %+v", ok, d)
		})
	}
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if e.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
