package arch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/testutil"
)

const completePattern = `pattern "retry-client" version="2" {
    purpose "A library that calls a service and retries what may be retried."
    kind "library"
    skeleton """
        exposes one call that takes a request and gives a reply
        """
    rule "A retry waits longer each time."
    rule "A call that fails for good is not retried."
    class "budget"
    flagged #true
    from "retry.Do @ 4c1e9b2"
    good "examples/good.go"
    bad "examples/bad.go"
}
`

// lintPattern writes a pattern file and its two examples into a new folder
// and checks it; the pattern text is what a case varies.
func lintPattern(t *testing.T, text string, examples ...string) []diag.Problem {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"pattern.kdl": text}
	for _, e := range examples {
		files[e] = "package examples\n"
	}
	testutil.Write(t, dir, files)
	problems, err := LintPattern(filepath.Join(dir, "pattern.kdl"))
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

func patternCodes(problems []diag.Problem) []string {
	var out []string
	for _, p := range problems {
		out = append(out, p.Code)
	}
	return out
}

func TestPatternComplete(t *testing.T) {
	if p := lintPattern(t, completePattern, "examples/good.go", "examples/bad.go"); len(p) != 0 {
		t.Errorf("a complete pattern file has problems: %v", p)
	}
	// the optional lines may be left out
	text := strings.NewReplacer("    class \"budget\"\n", "", "    flagged #true\n", "", "    from \"retry.Do @ 4c1e9b2\"\n", "").Replace(completePattern)
	if p := lintPattern(t, text, "examples/good.go", "examples/bad.go"); len(p) != 0 {
		t.Errorf("a pattern file without a class and a flag has problems: %v", p)
	}
}

func TestPatternMissingField(t *testing.T) {
	for _, c := range []struct {
		what, from, to, code string
	}{
		{"name", `pattern "retry-client" version="2"`, `pattern version="2"`, "missing-name"},
		{"version", ` version="2"`, ``, "missing-version"},
		{"purpose", "    purpose \"A library that calls a service and retries what may be retried.\"\n", "", "missing-purpose"},
		{"kind", "    kind \"library\"\n", "", "missing-kind"},
		{"skeleton", "    skeleton \"\"\"\n        exposes one call that takes a request and gives a reply\n        \"\"\"\n", "", "missing-skeleton"},
		{"rules", "    rule \"A retry waits longer each time.\"\n    rule \"A call that fails for good is not retried.\"\n", "", "missing-rule"},
		{"good example line", "    good \"examples/good.go\"\n", "", "missing-good"},
		{"bad example line", "    bad \"examples/bad.go\"\n", "", "missing-bad"},
	} {
		if !strings.Contains(completePattern, c.from) {
			t.Fatalf("%s: the case does not match the pattern text", c.what)
		}
		text := strings.Replace(completePattern, c.from, c.to, 1)
		got := patternCodes(lintPattern(t, text, "examples/good.go", "examples/bad.go"))
		if len(got) != 1 || got[0] != c.code {
			t.Errorf("without a %s: %v, want [%s]", c.what, got, c.code)
		}
	}
}

func TestPatternEmptyField(t *testing.T) {
	for _, from := range []string{`purpose "A library that calls a service and retries what may be retried."`, `kind "library"`, `version="2"`} {
		text := strings.Replace(completePattern, from, strings.Replace(from, `"`+strings.SplitN(from, `"`, 3)[1]+`"`, `""`, 1), 1)
		if p := lintPattern(t, text, "examples/good.go", "examples/bad.go"); len(p) == 0 {
			t.Errorf("an empty value passes: %s", from)
		}
	}
}

func TestPatternMissingExampleFile(t *testing.T) {
	for _, c := range []struct {
		have []string
		want string
	}{
		{[]string{"examples/good.go"}, `the bad example "examples/bad.go" does not exist`},
		{[]string{"examples/bad.go"}, `the good example "examples/good.go" does not exist`},
	} {
		p := lintPattern(t, completePattern, c.have...)
		if len(p) != 1 || p[0].Code != "missing-example" || !strings.Contains(p[0].Msg, c.want) {
			t.Errorf("with only %v: %v", c.have, p)
		}
	}
	if p := lintPattern(t, completePattern); len(patternCodes(p)) != 2 {
		t.Errorf("with neither example: %v", p)
	}
	// a folder is not an example file
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"pattern.kdl": completePattern, "examples/good.go/x": "", "examples/bad.go": ""})
	p, err := LintPattern(filepath.Join(dir, "pattern.kdl"))
	if err != nil || len(p) != 1 || p[0].Code != "missing-example" {
		t.Errorf("a folder as an example: %v %v", p, err)
	}
}

func TestPatternExamplesStayBesideIt(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"outside.go": "", "in/examples/bad.go": "", "in/pattern.kdl": strings.Replace(completePattern, `"examples/good.go"`, `"../outside.go"`, 1)})
	p, err := LintPattern(filepath.Join(dir, "in", "pattern.kdl"))
	if err != nil || len(p) != 1 || p[0].Code != "example-outside" {
		t.Errorf("an example outside the folder: %v %v", p, err)
	}
}

func TestPatternOtherProblems(t *testing.T) {
	for _, c := range []struct {
		what, text, code string
	}{
		{"a syntax error", `pattern "x" version="1" {`, "syntax"},
		{"no pattern line", "", "no-pattern-line"},
		{"another line", completePattern + "node \"x\" kind=\"library\"\n", "unknown-line"},
		{"two patterns", completePattern + completePattern, "duplicate-pattern"},
		{"an unknown line inside", strings.Replace(completePattern, "    rule \"A retry", "    mood \"calm\"\n    rule \"A retry", 1), "unknown-line"},
		{"a record kind", strings.Replace(completePattern, `kind "library"`, `kind "decision"`, 1), "unknown-kind"},
		{"an unknown kind", strings.Replace(completePattern, `kind "library"`, `kind "gadget"`, 1), "unknown-kind"},
		{"an unknown class", strings.Replace(completePattern, `class "budget"`, `class "fast"`, 1), "bad-value"},
		{"a flag that is not a boolean", strings.Replace(completePattern, `flagged #true`, `flagged "yes"`, 1), "bad-value"},
		{"two from lines", strings.Replace(completePattern, "    good", "    from \"again\"\n    good", 1), "duplicate-line"},
		{"two purposes", strings.Replace(completePattern, "    kind", "    purpose \"again\"\n    kind", 1), "duplicate-line"},
		{"an unknown property", strings.Replace(completePattern, `version="2"`, `version="2" id="x"`, 1), "unknown-property"},
	} {
		got := patternCodes(lintPattern(t, c.text, "examples/good.go", "examples/bad.go"))
		found := false
		for _, g := range got {
			found = found || g == c.code
		}
		if !found {
			t.Errorf("%s: %v, want %s", c.what, got, c.code)
		}
	}
}

func TestPatternProblemsHavePlaces(t *testing.T) {
	p := lintPattern(t, strings.Replace(completePattern, `kind "library"`, `kind "gadget"`, 1), "examples/good.go", "examples/bad.go")
	if len(p) != 1 || p[0].Loc.Line != 3 || p[0].Loc.Col < 1 || !strings.HasSuffix(p[0].Loc.File, "pattern.kdl") || p[0].Severity != diag.Error {
		t.Errorf("%+v", p)
	}
}

func TestPatternFileMustExist(t *testing.T) {
	if _, err := LintPattern(filepath.Join(t.TempDir(), "none.kdl")); !os.IsNotExist(unwrap(err)) {
		t.Errorf("a file that is not there: %v", err)
	}
}

func unwrap(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
}

func TestPatternExample(t *testing.T) {
	p, err := LintPattern("../../examples/patterns/bounded-lookup/pattern.kdl")
	if err != nil || len(p) != 0 {
		t.Errorf("the example pattern: %v %v", p, err)
	}
}
