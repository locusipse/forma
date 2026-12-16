package cli

import (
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

func appendTo(t *testing.T, file, text string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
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
// product feature and no internal one.
func TestCheck8ProductView(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	doc := renderProductOf(t, dir)
	golden(t, "product.md", doc)

	for _, want := range []string{
		"### borrow-a-book", "A member borrows a book.",
		"A member who borrows a held book sees its due date.",
		"Given a book with one free copy", "When a member borrows it", "Then the loan has a due date",
		"Who has which copy, and when it is due back.",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the product view lacks %q:\n%s", want, doc)
		}
	}
	// The internal feature leaves no trace: not its name, its intent, its
	// invariant, nor its short id. Nor does a component.
	for _, bad := range []string{
		"loan-audit-trail", "Staff can see every change", "Every change to a loan leaves one audit entry",
		"audit", shortID("FEAT-01a27f54-f150-72c9-87e4-811d4a201200"),
		"loans", "desk", "return-copy", "01a27f54", "SVC-", "SYS-",
	} {
		if bad != "" && strings.Contains(doc, bad) {
			t.Errorf("the product view holds %q:\n%s", bad, doc)
		}
	}
	if !strings.Contains(doc, shortID("FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14")) {
		t.Errorf("the product feature has no short id:\n%s", doc)
	}
}

// Open questions and proposals about a product feature are listed as not
// decided; those about an internal feature, and the decided ones, are not.
// A product feature that lands on no system has a group of its own.
func TestCheck8ProductViewNotDecided(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	appendTo(t, filepath.Join(dir, "graph", "lending.kdl"), fmt.Sprintf(`
node "due-date-wording" kind="question" status="open" undo="cheap" id=%q {
    about "lending.borrow-a-book"
    option "Say due on the day."
    option "Say due by closing time."
    recommend "Say due by closing time."
    text "How should a due date read?"
}

node "renewals" kind="proposal" status="open" id=%q {
    about "lending.borrow-a-book"
    text #"""
        Let a member renew
        a loan once.
        """#
}

node "old-wording" kind="question" status="answered" undo="cheap" id=%q {
    about "lending.borrow-a-book"
    option "Settled wording."
    text "Settled wording."
}

node "audit-retention" kind="question" status="open" undo="costly" id=%q {
    about "lending.loan-audit-trail"
    option "Keep audit entries one year."
    text "How long are audit entries kept?"
}
`, fixedID(t, "question", 1), fixedID(t, "proposal", 2), fixedID(t, "question", 3), fixedID(t, "question", 4)))
	appendTo(t, filepath.Join(dir, "graph", "atlas.kdl"), fmt.Sprintf(`
node "sign-in" kind="feature" audience="product" id=%q {
    intent "A member signs in."
    accept "A member with the right card number is signed in."
}
`, fixedID(t, "feature", 5)))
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
	appendTo(t, filepath.Join(a, "graph", "atlas.kdl"), fmt.Sprintf(`
node "sign-in" kind="feature" audience="product" id=%q {
    intent "A member signs in."
    accept "A member with the right card number is signed in."
}
`, fixedID(t, "feature", 6)))
	if renderProductOf(t, a) == first {
		t.Error("a new product feature did not change the view")
	}
}

func TestRenderRefusesGraphWithErrors(t *testing.T) {
	dir := testutil.Copy(t, "../arch/testdata/violations")
	code, out, errw := run("render", dir, "product")
	if code != ExitProblems || out != "" {
		t.Errorf("violations: exit %d\n%s%s", code, out, errw)
	}
	line := regexp.MustCompile(`(?m)^\S+\.kdl:\d+:\d+: (error|warning): .+ \[[a-z-]+\]$`)
	if got := len(line.FindAllString(errw, -1)); got < 25 || !strings.Contains(errw, "nothing is rendered") {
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
