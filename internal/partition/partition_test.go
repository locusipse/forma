package partition_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/project"
)

const example = "../../examples/intent-maps/tic-tac-toe"

func system(t *testing.T, dir string) *project.System {
	t.Helper()
	p, err := project.Find(project.Args{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	problems, err := p.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("the fixture does not validate: %v", problems)
	}
	return p.Systems[0]
}

func names(p *partition.Partition) string {
	var out []string
	for _, u := range p.Units {
		out = append(out, u.Name)
	}
	return strings.Join(out, " ")
}

// TestTicTacToe is acceptance check C3: six units in the order the
// proposal gives, written as valid KDL version 2.
func TestTicTacToe(t *testing.T) {
	s := system(t, example)
	p, err := partition.Build(s.Map, s.Target("terminal-c"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(p), "board place-mark detect-outcome game-view play keyboard-pick"; got != want {
		t.Errorf("units: got %q, want %q", got, want)
	}
	out := p.Encode(partition.Header("../intent", "../targets/terminal-c.kdl"))
	doc, err := kdl.ParseVersion(out, kdl.V2)
	if err != nil {
		t.Fatalf("the partition is not KDL version 2: %v\n%s", err, out)
	}
	if n := len(kdl.Active(doc.Nodes)); n != 1 {
		t.Errorf("want one partition node, got %d", n)
	}
	board, place := p.Unit("board"), p.Unit("place-mark")
	if strings.Join(board.Implements, " ") != "board.put board.read board.clear" || board.Feature != "" {
		t.Errorf("board is the interface unit of a domain with no feature: %+v", board)
	}
	if strings.Join(place.Needs, " ") != "board" || place.Path != "src/rules/" {
		t.Errorf("place-mark: %+v", place)
	}
	if got := strings.Join(place.Covers, " "); got != "place-mark.1 place-mark.2 place-mark.3 rejections.1" {
		t.Errorf("place-mark covers %q", got)
	}
	if got := strings.Join(place.Invariants, " "); got != "rules.inv1 rules.inv2 rules.inv3" {
		t.Errorf("place-mark inherits %q", got)
	}
	// What the prototype found: the map does not say which feature
	// implements an operation, so a feature unit implements nothing yet.
	if len(place.Implements) != 0 {
		t.Errorf("place-mark implements %v", place.Implements)
	}
	back, problems, err := partition.Read(writeTemp(t, out))
	if err != nil || len(problems) > 0 || names(back) != names(p) {
		t.Errorf("read back: %v %v %q", err, problems, names(back))
	}
}

// TestWeb checks the design's claim: the web target's first five units are
// the terminal target's, and click-pick and share-link replace the last.
func TestWeb(t *testing.T) {
	s := system(t, example)
	p, err := partition.Build(s.Map, s.Target("web"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(p), "board place-mark detect-outcome game-view play click-pick share-link"; got != want {
		t.Errorf("units: got %q, want %q", got, want)
	}
}

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.kdl")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMergeCases(t *testing.T) {
	s := system(t, example)
	p, err := partition.Build(s.Map, s.Target("terminal-c"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "terminal-c.kdl")
	place := p.Unit("place-mark")
	write := func(body string) {
		path := partition.CasesFile(file, "place-mark")
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(body), 0o644)
	}
	good := `cases unit="place-mark" inputs="` + place.Inputs + `" {
    case "legal move" rule="place-mark.1" {
        given "an empty grid and X to move"
        when "X picks a cell"
        then "the cell holds X and it is O's turn"
        variant "corner" cell=1
        variant "centre" cell=5
    }
    case "occupied" rule="place-mark.2" { given "cell 5 holds X"; when "O picks cell 5"; then "rejected"; }
    case "outside" rule="place-mark.3" { when "a player picks cell 10"; then "rejected"; }
    case "why" rule="rejections.1" { when "a pick is rejected"; then "the reason is given"; }
}
`
	write(good)
	problems, err := p.MergeCases(file)
	if err != nil || len(problems) > 0 || place.CaseStatus != "merged" || len(place.Cases) != 4 {
		t.Fatalf("merge: %v %v %s %d", err, problems, place.CaseStatus, len(place.Cases))
	}
	out := p.Encode("")
	if _, err := kdl.ParseVersion(out, kdl.V2); err != nil || !strings.Contains(string(out), `variant "centre" cell=5`) {
		t.Errorf("cases not written: %v\n%s", err, out)
	}

	write(strings.Replace(good, `rule="place-mark.3"`, `rule="place-mark.9"`, 1))
	place.Cases, place.CaseStatus = nil, "missing"
	problems, _ = p.MergeCases(file)
	if !hasCode(problems, "invented-case") || !hasCode(problems, "uncased-rule") || place.CaseStatus != "missing" {
		t.Errorf("an invented case was taken: %v", problems)
	}

	write(strings.Replace(good, place.Inputs, "sha256:old", 1))
	place.Cases, place.CaseStatus = nil, "missing"
	if problems, _ = p.MergeCases(file); len(problems) != 0 || place.CaseStatus != "stale" {
		t.Errorf("stale cases were taken: %v %s", problems, place.CaseStatus)
	}
}

func hasCode(ps []intent.Problem, code string) bool {
	for _, p := range ps {
		if p.Code == code {
			return true
		}
	}
	return false
}

// TestFresh checks that a partition goes stale when the map changes, and
// not when only a comment does.
func TestFresh(t *testing.T) {
	dir := t.TempDir()
	copyDir(t, example, dir)
	s := system(t, dir)
	tc := s.Target("terminal-c")
	p, _ := partition.Build(s.Map, tc)
	path := writeTemp(t, p.Encode(""))
	if ps, err := partition.CheckFresh(path, s.Map, s.Targets); err != nil || len(ps) != 0 {
		t.Fatalf("fresh partition reported: %v %v", err, ps)
	}
	features := filepath.Join(dir, "intent", "features.kdl")
	src, _ := os.ReadFile(features)
	os.WriteFile(features, append([]byte("// a new comment\n"), src...), 0o644)
	if ps, _ := partition.CheckFresh(path, s.Map, s.Targets); len(ps) != 0 {
		t.Errorf("a comment made the partition stale: %v", ps)
	}
	os.WriteFile(features, []byte(strings.Replace(string(src), "turn passes", "turn moves on", 1)), 0o644)
	if ps, _ := partition.CheckFresh(path, s.Map, s.Targets); !hasCode(ps, "stale-partition") {
		t.Errorf("a changed rule did not make the partition stale: %v", ps)
	}
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
