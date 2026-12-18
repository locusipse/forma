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
	Err  string          `json:"err,omitempty"` // what the program said when it failed
}

func run(t *testing.T, bin string, args ...string) ([]byte, int) {
	out, _, code := runErr(t, bin, args...)
	return out, code
}

// runErr is run that also returns what the program wrote to its standard
// error.
func runErr(t *testing.T, bin string, args ...string) ([]byte, string, int) {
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
	return stdout.Bytes(), strings.TrimSpace(stderr.String()), code
}

// differences counts what normalize took out of an answer, to show that each
// expected difference does occur.
type differences struct {
	positions, productRows, productParents, listOrder int
}

// unordered names the lists whose order is allowed to differ, by the key they
// stand under in an answer: the children of a node, the evals of a node, the
// gaps, and the two lists that follow the order of all nodes of the graph, the
// nodes of the status and the shape rows. Every other list, the queue, a
// closure, a thread, the nodes that require or are required, the components
// of a build, is compared in order.
var unordered = map[string]bool{"children": true, "evals": true, "gaps": true, "nodes": true, "shape": true}

// normalize leaves out the four things that differ between the view of the
// KDL and the view of the folders, and only these:
//
//  1. where a node is written (file, line and col): a KDL file and a line, or
//     a node.json;
//  2. the product node, a node the KDL had no line for: its row, wherever a
//     list of every node names it;
//  3. the parent of what stands at the top of the graph (a system, an outside
//     node, a record written in the atlas): none in the KDL, the product now;
//  4. the order of the lists in unordered. The KDL gave the order the nodes
//     and lines were written in; the folder gives the order of the nodes
//     among their siblings (the order they were minted in) and, for the evals
//     of a node, the order its manifest has: the invariants, the accept
//     entries, then the promise and the budget of each exposure, where the
//     KDL had them in the order written. Those lists are compared by the ID of
//     their rows, so the same rows are there whatever the order. With order
//     false nothing is sorted, which shows where an order differs.
func normalize(v any, product string, d *differences, order bool, key ...string) any {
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
			out[k] = normalize(e, product, d, order, k)
		}
		return out
	case []any:
		out := []any{}
		for _, e := range x {
			if m, ok := e.(map[string]any); ok && m["id"] == product {
				d.productRows++
				continue
			}
			out = append(out, normalize(e, product, d, order, key...))
		}
		if order && len(key) > 0 && unordered[key[0]] && rowList(out) {
			sort.SliceStable(out, func(i, j int) bool { return rowID(out[i]) < rowID(out[j]) })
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
			ok, failed := 0, 0
			for _, w := range want {
				got, msg, code := runErr(t, bin, append([]string{"query", project}, w.Args...)...)
				if code != w.Exit {
					t.Errorf("query %v: exit %d, was %d", w.Args, code, w.Exit)
					continue
				}
				if w.Exit != 0 {
					if msg != w.Err {
						t.Errorf("query %v: said %q, said %q", w.Args, msg, w.Err)
					}
					failed++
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
				a = normalize(a, product, &none, true)
				if none.productRows+none.productParents != 0 {
					t.Fatalf("the product is in an answer of the KDL: %v", w.Args)
				}
				// compared in order, then with the unordered lists sorted: the
				// answers that only the second makes equal are the reordered ones
				var scratch differences
				inOrder := reflect.DeepEqual(normalize(want0(t, w), product, &scratch, false), normalize(g, product, &scratch, false))
				g = normalize(g, product, &d, true)
				if !reflect.DeepEqual(a, g) {
					ja, _ := json.MarshalIndent(a, "", " ")
					jg, _ := json.MarshalIndent(g, "", " ")
					t.Errorf("query %v differs\nKDL:\n%s\nfolders:\n%s", w.Args, ja, jg)
					continue
				}
				if !inOrder {
					d.listOrder++
				}
				ok++
			}
			if ok == 0 {
				t.Fatal("no query was compared")
			}
			// the listed differences do occur: nothing else was left out
			if d.productRows == 0 || d.productParents == 0 || d.positions == 0 || d.listOrder == 0 {
				t.Errorf("an expected difference never occurred: %+v", d)
			}
			t.Logf("%d queries answer the same and %d fail with the same message; left out: %+v", ok, failed, d)
		})
	}
}

// want0 is the answer of the KDL as it was recorded.
func want0(t *testing.T, w golden) any {
	t.Helper()
	var a any
	if err := json.Unmarshal(w.Out, &a); err != nil {
		t.Fatal(err)
	}
	return a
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

// A pattern file converts into the pattern.json and the purpose file that the
// example pattern of this repository holds, and the folder lints.
func TestConvertPattern(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "patterns", "bounded-lookup", "pattern.kdl"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertPattern(src)
	if err != nil {
		t.Fatal(err)
	}
	if res.Name != "bounded-lookup" {
		t.Errorf("name %q", res.Name)
	}
	example := filepath.Join("..", "..", "examples", "patterns", "bounded-lookup")
	for name, got := range res.Files {
		want, err := os.ReadFile(filepath.Join(example, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from the example pattern:\n%s", name, got)
		}
	}
	if len(res.Files) != 2 {
		t.Errorf("%d files, want pattern.json and purpose.md", len(res.Files))
	}

	// the folder lints with the examples beside it
	dir := filepath.Join(t.TempDir(), "patterns", res.Name)
	copyDir(t, example, dir)
	if err := write(dir, res.Files); err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, forma(t), "lint", dir); code != 0 {
		t.Errorf("the converted pattern does not lint (exit %d):\n%s", code, out)
	}
}

func TestConvertPatternRefusals(t *testing.T) {
	const head = `pattern "p" version="1" {
    purpose "x"
    kind "library"
    skeleton "y"
    rule "r"
    good "good/a.go"
    bad "bad/a.go"
`
	cases := []struct{ name, src, want string }{
		{"flagged with no value", head + "    flagged\n}\n", "flagged is #true or #false"},
		{"flagged with a string", head + "    flagged \"yes\"\n}\n", "flagged is #true or #false"},
		{"no good example", strings.Replace(head, "    good \"good/a.go\"\n", "", 1) + "}\n", "0 good lines"},
		{"two patterns", head + "}\n" + head + "}\n", "one pattern line"},
		{"no pattern", "// nothing\n", "no pattern line"},
		{"no name", "pattern {\n}\n", "no name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ConvertPattern([]byte(c.src))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want one that says %q", err, c.want)
			}
		})
	}
	res, err := ConvertPattern([]byte(head + "    flagged #true\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Files["pattern.json"]), `"flagged": true`) {
		t.Errorf("flagged #true is lost:\n%s", res.Files["pattern.json"])
	}
}

func TestConvertRefusesACommentedOutRecord(t *testing.T) {
	const system = `node "catalog" kind="system" id="SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf" {
    intent "Which books the library holds."
}
`
	cases := []struct{ name, src string }{
		{"decision", system + `/-node "use-redis" kind="decision" status="accepted" id="ADR-01a27f54-e1b5-77bd-80bc-344b08653dd5" {
    about "catalog"
    text "Keep it in Redis."
}
`},
		{"record with no status", system + `/-node "ask" kind="question" id="Q-01a27f54-e1b5-77bd-80bc-344b08653dd6" {
    about "catalog"
    text "Why?"
}
`},
		{"record in a commented-out node", `/-node "catalog" kind="system" id="SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf" {
    intent "Which books the library holds."
    node "use-redis" kind="decision" status="accepted" id="ADR-01a27f54-e1b5-77bd-80bc-344b08653dd5" {
        about "catalog"
        text "Keep it in Redis."
    }
}
`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "atlas.kdl"), []byte(c.src), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := ConvertGraph(dir, Options{Product: "library"})
			if err == nil || !strings.Contains(err.Error(), "is commented out") {
				t.Errorf("error %v, want one that says the record is commented out", err)
			}
		})
	}
}

// manifestOf reads the node.json of the node folder that holds a node of the
// given name.
func manifestOf(t *testing.T, files map[string][]byte, name string) map[string]any {
	t.Helper()
	for p, b := range files {
		if !strings.HasSuffix(p, "/node.json") {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m["name"] == name {
			return m
		}
	}
	t.Fatalf("no node %q in the converted files", name)
	return nil
}

func convertSource(t *testing.T, src string) map[string][]byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "atlas.kdl"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := ConvertGraph(dir, Options{Product: "library"})
	if err != nil {
		t.Fatal(err)
	}
	return res.Files
}

const catalogNode = `node "catalog" kind="system" id="SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf" {
    intent "Which books the library holds."
}
`

// The comment that opens atlas.kdl is the background of the product: a prose
// file of the product node, the comment without its slashes.
func TestConvertKeepsTheOpeningCommentAsTheProductBackground(t *testing.T) {
	files := convertSource(t, "// A small library: books\n// and the people who borrow them.\n//\n// Two systems.\n\n"+catalogNode)
	prod := manifestOf(t, files, "library")
	list, _ := prod["files"].([]any)
	if len(list) != 1 || !reflect.DeepEqual(list[0], map[string]any{"path": "background.md", "type": "prose"}) {
		t.Fatalf("the product lists %v, want its background as prose", prod["files"])
	}
	got := string(files[prod["id"].(string)+"/background.md"])
	want := "A small library: books\nand the people who borrow them.\n\nTwo systems.\n"
	if got != want {
		t.Errorf("background %q, want %q", got, want)
	}
}

func TestConvertWritesNoBackgroundWithoutAnOpeningComment(t *testing.T) {
	files := convertSource(t, catalogNode+"// a comment after the node\n")
	prod := manifestOf(t, files, "library")
	if list, _ := prod["files"].([]any); len(list) != 0 {
		t.Errorf("the product lists %v, want no file", list)
	}
	for p := range files {
		if strings.HasSuffix(p, "/background.md") {
			t.Errorf("%s was written for a graph with no opening comment", p)
		}
	}
}

func TestConvertRefusesAnOpeningBlockComment(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "atlas.kdl"), []byte("/* about the product */\n"+catalogNode), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ConvertGraph(dir, Options{Product: "library"}); err == nil || !strings.Contains(err.Error(), "block comment") {
		t.Errorf("error %v, want one that says a block comment cannot be read", err)
	}
}

// Only a node whose own block was commented out is parked in its manifest. A
// node written in it is parked by the node folder's own rule, so its manifest
// has no status.
func TestConvertParksOnlyTheNodeWhoseBlockWasCommentedOut(t *testing.T) {
	files := convertSource(t, catalogNode+`/-node "search" kind="component" id="CMP-01a27f54-e1b5-77bd-80bc-344b08653d01" {
    intent "Finds a book."
    node "index" kind="component" id="CMP-01a27f54-e1b5-77bd-80bc-344b08653d02" {
        intent "Keeps the words."
    }
}
`)
	if s := manifestOf(t, files, "search")["status"]; s != "parked" {
		t.Errorf("the commented-out node has status %v, want parked", s)
	}
	if s, ok := manifestOf(t, files, "index")["status"]; ok {
		t.Errorf("the node written in it has status %v, want none: it is parked by its parent", s)
	}
	if s := manifestOf(t, files, "catalog")["status"]; s != nil {
		t.Errorf("an active node has status %v", s)
	}
}

// A node whose own block is commented out inside an active node is parked, and
// the nodes of its own block are not written as parked.
func TestConvertParksANestedNodeOnItsOwn(t *testing.T) {
	files := convertSource(t, `node "catalog" kind="system" id="SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf" {
    intent "Which books the library holds."
    /-node "search" kind="component" id="CMP-01a27f54-e1b5-77bd-80bc-344b08653d01" {
        intent "Finds a book."
        node "index" kind="component" id="CMP-01a27f54-e1b5-77bd-80bc-344b08653d02" {
            intent "Keeps the words."
        }
    }
}
`)
	if s := manifestOf(t, files, "search")["status"]; s != "parked" {
		t.Errorf("status %v, want parked", s)
	}
	if s := manifestOf(t, files, "index")["status"]; s != nil {
		t.Errorf("the node under it has status %v, want none", s)
	}
}

// A budget is a measure and may have no limit: the manifest keeps the measure
// and writes no under.
func TestConvertKeepsABudgetWithoutALimit(t *testing.T) {
	files := convertSource(t, catalogNode+`node "cache" kind="library" id="LIB-01a27f54-e1b5-77be-80bc-344b08653d03" {
    intent "Keeps tokens."
    exposes "read" {
        budget "Read 1,000 tokens"
    }
}
`)
	ex, _ := manifestOf(t, files, "cache")["exposes"].([]any)
	if len(ex) != 1 {
		t.Fatalf("exposes %v", ex)
	}
	if b := ex[0].(map[string]any)["budget"]; !reflect.DeepEqual(b, map[string]any{"measure": "Read 1,000 tokens"}) {
		t.Errorf("budget %v, want its measure and no under", b)
	}
}
