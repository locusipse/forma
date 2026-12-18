package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/archview"
	"github.com/locusipse/forma/internal/testutil"
)

var update = flag.Bool("update", false, "rewrite the kept files the tests compare with")

const viewGoldens = "testdata/views"

// golden compares got with a kept file. Run the test with -update to write
// the file again, and read the change before keeping it.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(viewGoldens, name)
	if *update {
		if err := os.MkdirAll(viewGoldens, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s is not what forma writes now; run this test with -update and read the change\n--- got\n%s", path, got)
	}
}

func renderProductOf(t *testing.T, dir string) string {
	t.Helper()
	code, out, errw := run("render", dir, "product")
	if code != ExitOK || errw != "" {
		t.Fatalf("render: exit %d\n%s%s", code, out, errw)
	}
	b, err := os.ReadFile(filepath.Join(dir, archview.Folder, "product.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fixedID is a valid ID of the kind that is the same in every run, so that
// a golden can hold it.
func fixedID(t *testing.T, kind string, n int) string {
	t.Helper()
	prefix, ok := arch.Prefix(kind)
	if !ok {
		t.Fatalf("no kind %s", kind)
	}
	return fmt.Sprintf("%s-01a27f54-f150-7a%02x-a144-%012x", prefix, n, n)
}

// Acceptance check 8: the product view, projected to Markdown, holds every
// product feature and no internal one. The features are read from the graph,
// not listed by hand, so a feature added to the example is checked too.
func TestCheck8ProductView(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	// give the internal feature an accept with steps, so that the view's
	// refusal to name any part of it is exercised
	editNode(t, dir, "lending.loan-audit-trail", func(m map[string]any) {
		if m["audience"] != "internal" {
			t.Fatal("the example's internal feature has changed; update this test")
		}
		m["accept"] = []any{map[string]any{
			"name":  "Staff see the entry for a change.",
			"given": []any{"a loan was returned"}, "when": []any{"staff open the loan history"}, "then": []any{"one entry names the return"},
		}}
	})
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Fatalf("lint: exit %d\n%s", code, out)
	}
	doc := renderProductOf(t, dir)
	golden(t, "product.md", doc)

	g, _, err := arch.Load(filepath.Join(dir, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	var product, internal int
	for _, n := range g.Nodes {
		if n.Kind != "feature" {
			continue
		}
		var texts []string
		if in := n.Manifest.Intent; in != "" {
			texts = append(texts, in)
		}
		for _, a := range n.Manifest.Accept {
			texts = append(texts, a.Name)
			texts = append(texts, a.Given...)
			texts = append(texts, a.When...)
			texts = append(texts, a.Then...)
		}
		if n.Manifest.Audience == "product" {
			product++
			// the name, each accept line and each step, given its word
			if !strings.Contains(doc, "### "+n.Name+"\n") {
				t.Errorf("the product view lacks the feature %s:\n%s", n.Name, doc)
			}
			for _, text := range texts {
				if !strings.Contains(doc, text) {
					t.Errorf("the product view lacks %q of %s:\n%s", text, n.Name, doc)
				}
			}
			if !strings.Contains(doc, shortID(n.ID)) {
				t.Errorf("the feature %s has no short id:\n%s", n.Name, doc)
			}
			continue
		}
		internal++
		// An internal feature leaves no trace: not its name, its intent, its
		// accept lines and their steps, its invariant, nor its short id.
		texts = append(texts, n.Name, shortID(n.ID))
		texts = append(texts, n.Manifest.Invariants...)
		for _, text := range texts {
			if strings.Contains(doc, text) {
				t.Errorf("the product view holds %q of the internal feature %s:\n%s", text, n.Name, doc)
			}
		}
	}
	if product == 0 || internal == 0 {
		t.Fatalf("the example has %d product and %d internal features; both are needed", product, internal)
	}
	for _, want := range []string{"Given a book with one free copy", "When a member borrows it", "Then the loan has a due date"} {
		if !strings.Contains(doc, want) {
			t.Errorf("the product view lacks %q:\n%s", want, doc)
		}
	}
	// The view opens with the product's name and the background of the
	// product node.
	if !strings.HasPrefix(doc, "# lending-desk\n") {
		t.Errorf("the product view does not open with the product's name:\n%s", doc)
	}
	if !strings.Contains(doc, "Level one of a small lending library") {
		t.Errorf("the product view lacks the background of the product:\n%s", doc)
	}
	// No component of the system shows either. The name of the product, which
	// opens the document, is not one.
	_, body, _ := strings.Cut(doc, "\n")
	for _, bad := range []string{"loans", "desk", "return-copy", "01a27f54", "SVC-", "SYS-", "audit"} {
		if strings.Contains(body, bad) {
			t.Errorf("the product view holds %q:\n%s", bad, doc)
		}
	}
}

// A text of the graph that holds Markdown, over several lines, does not
// change the structure of the view: no heading, list, quote, fence, table,
// link or comment of its own.
func TestCheck8ProductViewTextCannotBreakTheDocument(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	// "~" stands for a backtick, which a Go raw string cannot hold
	tick := func(s string) string { return strings.ReplaceAll(s, "~", "`") }
	addNode(t, dir, fixedID(t, "feature", 7), "feature", "hostile", "", map[string]any{
		"audience": "product",
		"intent":   "First line.\n# not a heading\n> not a quote\n- not a list\n1. not numbered\n" + tick("~~~") + "\n<!-- not a comment -->",
		"accept": []any{map[string]any{
			"name":  "# accept heading\n- accept list",
			"given": []any{"+ given plus | a | table\n2) given number"},
			"when":  []any{"*when* and _when_ and [a](http://x)"},
			"then":  []any{tick("~then~ and a \\\\ backslash")},
		}},
	}, "")
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Fatalf("lint: exit %d\n%s", code, out)
	}
	doc := renderProductOf(t, dir)

	heading := regexp.MustCompile(`^#{1,3} `)
	var headings int
	for _, line := range strings.Split(doc, "\n") {
		switch {
		case heading.MatchString(line):
			headings++
		case strings.HasPrefix(line, "```"), strings.HasPrefix(line, ">"), strings.HasPrefix(line, "<") && !strings.HasPrefix(line, "<!-- Generated by forma render"):
			t.Errorf("a line of the view starts a block of its own: %q", line)
		}
		if strings.HasPrefix(strings.TrimLeft(line, " "), "- ") && strings.Contains(line, "not a list") {
			t.Errorf("a text started a list item: %q", line)
		}
	}
	// the title, the group of lending, the group on no system, and one
	// heading for each of the product's features
	g, _, err := arch.Load(filepath.Join(dir, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	features := 0
	for _, n := range g.Nodes {
		if n.Kind == "feature" && n.Manifest.Audience == "product" {
			features++
		}
	}
	if want := 1 + 2 + features; headings != want {
		t.Errorf("the view has %d headings, want %d:\n%s", headings, want, doc)
	}
	// every text is one escaped line, as a paragraph or a list item
	for _, want := range []string{
		"\nFirst line. # not a heading \\> not a quote - not a list 1. not numbered \\`\\`\\` \\<!-- not a comment --\\>\n",
		"\n- \\# accept heading - accept list\n",
		"\n  - Given + given plus \\| a \\| table 2) given number\n",
		"\n  - When \\*when\\* and \\_when\\_ and \\[a\\](http://x)\n",
		"\n  - Then \\`then\\` and a \\\\\\\\ backslash\n",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the view lacks %q:\n%s", want, doc)
		}
	}
}

// Open questions and proposals about a product feature are listed as not
// decided; those about an internal feature, and the decided ones, are not.
// A product feature that lands on no system has a group of its own.
func TestCheck8ProductViewNotDecided(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	about := func(path string) map[string]any { return map[string]any{"about": []any{"@" + path}} }
	record := func(status string, extra map[string]any, path string) map[string]any {
		m := about(path)
		m["status"] = status
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	addNode(t, dir, fixedID(t, "question", 1), "question", "due-date-wording", "lending", record("open", map[string]any{
		"undo": "cheap", "options": []any{"Say due on the day.", "Say due by closing time."}, "recommend": "Say due by closing time."}, "lending.borrow-a-book"),
		"How should a due date read?")
	addNode(t, dir, fixedID(t, "proposal", 2), "proposal", "renewals", "lending", record("open", nil, "lending.borrow-a-book"),
		"Let a member renew\na loan once.")
	addNode(t, dir, fixedID(t, "question", 3), "question", "old-wording", "lending", record("answered", map[string]any{
		"undo": "cheap", "options": []any{"Settled wording."}}, "lending.borrow-a-book"), "Settled wording.")
	addNode(t, dir, fixedID(t, "question", 4), "question", "audit-retention", "lending", record("open", map[string]any{
		"undo": "costly", "options": []any{"Keep audit entries one year."}}, "lending.loan-audit-trail"), "How long are audit entries kept?")
	addNode(t, dir, fixedID(t, "feature", 5), "feature", "sign-in", "", map[string]any{
		"audience": "product", "intent": "A member signs in.",
		"accept": []any{map[string]any{"name": "A member with the right card number is signed in.", "given": []any{"a card"}, "when": []any{"it is read"}, "then": []any{"the member is in"}}},
	}, "")
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Fatalf("lint: exit %d\n%s", code, out)
	}
	doc := renderProductOf(t, dir)
	golden(t, "product-not-decided.md", doc)
	for _, want := range []string{
		"Not decided:", "Question `due-date-wording`: How should a due date read?", "Option: Say due on the day.",
		"Recommended: Say due by closing time.", "Proposal `renewals`: Let a member renew a loan once.",
		"## Across the product", "### sign-in", "A member with the right card number is signed in.",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the product view lacks %q:\n%s", want, doc)
		}
	}
	for _, bad := range []string{"old-wording", "Settled wording", "audit-retention", "audit entries", "loan-audit-trail"} {
		if strings.Contains(doc, bad) {
			t.Errorf("the product view holds %q:\n%s", bad, doc)
		}
	}
	if strings.Index(doc, "## lending") > strings.Index(doc, "## Across the product") {
		t.Errorf("the group of features on no system is not last:\n%s", doc)
	}
}

// The view is the same bytes for the same graph wherever the project is,
// and a second render leaves the file alone.
func TestCheck8ProductViewIsByteStable(t *testing.T) {
	a, b := testutil.Copy(t, graphExample), testutil.Copy(t, graphExample)
	first := renderProductOf(t, a)
	if renderProductOf(t, b) != first {
		t.Error("the same graph in another folder gave other bytes")
	}
	path := filepath.Join(a, archview.Folder, "product.md")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	code, out, errw := run("render", a, "product")
	if code != ExitOK || !strings.Contains(out, "up to date") || errw != "" {
		t.Errorf("second render: exit %d\n%s%s", code, out, errw)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("a render of an unchanged view rewrote the file: %v %v", info, err)
	}
	if renderProductOf(t, a) != first {
		t.Error("a second render changed the bytes")
	}
	// the folder holds the document and nothing left behind
	entries, _ := os.ReadDir(filepath.Join(a, archview.Folder))
	if len(entries) != 1 {
		t.Errorf("generated/ holds %d entries, want product.md only", len(entries))
	}
	// a changed graph gives a changed view
	addNode(t, a, fixedID(t, "feature", 6), "feature", "sign-in", "", map[string]any{
		"audience": "product", "intent": "A member signs in.",
		"accept": []any{map[string]any{"name": "A member with the right card number is signed in.", "given": []any{"a card"}, "when": []any{"it is read"}, "then": []any{"the member is in"}}},
	}, "")
	if renderProductOf(t, a) == first {
		t.Error("a new product feature did not change the view")
	}
}

func TestRenderRefusesGraphWithErrors(t *testing.T) {
	dir := violations(t)
	code, out, errw := run("render", dir, "product")
	if code != ExitProblems || out != "" {
		t.Errorf("violations: exit %d\n%s%s", code, out, errw)
	}
	line := regexp.MustCompile(`(?m)^\S+\.json:\d+:\d+: (error|warning): .+ \[[a-z-]+\]$`)
	if got := len(line.FindAllString(errw, -1)); got < 5 || !strings.Contains(errw, "nothing is rendered") {
		t.Errorf("%d problem lines in\n%s", got, errw)
	}
	if _, err := os.Stat(filepath.Join(dir, archview.Folder)); err == nil {
		t.Error("the refused render left a generated folder")
	}
}

func TestRenderUsage(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	for _, args := range [][]string{{"render"}, {"render", dir}, {"render", dir, "tech-spec"}, {"render", dir, "product", "extra"}} {
		if code, out, _ := run(args...); code != ExitUsage || out != "" {
			t.Errorf("%v: exit %d %q", args, code, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, archview.Folder)); err == nil {
		t.Error("a usage error wrote a generated folder")
	}
	if code, _, errw := run("render", dir, "tech-spec"); code != ExitUsage || !strings.Contains(errw, "product") {
		t.Errorf("an unknown view does not name the views: %q", errw)
	}
	_, out, _ := run("help")
	if !strings.Contains(out, "  render ") {
		t.Error("help does not list render")
	}
	if code, _, _ := run("render", filepath.Join(dir, "nowhere"), "product"); code != ExitUsage {
		t.Errorf("a folder with no graph: exit %d", code)
	}
}

// A project named by its graph folder writes beside it, as the view does.
func TestRenderFromTheGraphFolder(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	if code, _, errw := run("render", filepath.Join(dir, "graph"), "product"); code != ExitOK {
		t.Fatalf("exit %d %s", code, errw)
	}
	if _, err := os.Stat(filepath.Join(dir, archview.Folder, "product.md")); err != nil {
		t.Error(err)
	}
}
