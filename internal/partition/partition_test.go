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
	for _, pr := range problems {
		if pr.Severity == intent.Error {
			t.Fatalf("the fixture does not validate: %v", problems)
		}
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

// TestTicTacToe is acceptance check C3: seven units in the order the
// proposal gives, written as valid KDL version 2.
func TestTicTacToe(t *testing.T) {
	s := system(t, example)
	p, err := partition.Build(s.Map, s.Target("terminal-c"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(p), "board place-mark detect-outcome game-view new-game play keyboard-pick"; got != want {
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
	// A feature unit carries what its feature implements (P-188).
	if got := strings.Join(place.Implements, " "); got != "rules.place" {
		t.Errorf("place-mark implements %q", got)
	}
	if got := strings.Join(p.Unit("game-view").Implements, " "); got != "rules.view" {
		t.Errorf("game-view implements %q", got)
	}
	if got := p.Unit("detect-outcome").Implements; len(got) != 0 {
		t.Errorf("detect-outcome implements %v", got)
	}
	// play calls rules.place, rules.view and rules.restart, each with an
	// implementer, and so needs place-mark, game-view and new-game, with
	// detect-outcome ahead of them.
	if got := strings.Join(p.Unit("play").Needs, " "); got != "place-mark detect-outcome game-view new-game" {
		t.Errorf("play needs %q", got)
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
	if got, want := names(p), "board place-mark detect-outcome game-view new-game play click-pick share-link"; got != want {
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

// implMap is a small map for the implementer checks: domain a exposes go,
// domain b calls it. slow comes before fast in source order, so a caller
// that needs every feature unit of a differs from one that needs fast.
const implMap = `system "s" {
    levels "low" "high"
    domain "a" level="low" {
        exposes "a.api" { op "go"; }
    }
    domain "b" level="high" { uses "a"; }
}
`

const implTarget = `target "t" {
    language "Go"
    layout {
        domain "a" path="a/"
        domain "b" path="b/"
    }
}
`

func implFeatures(implements string) string {
	return `feature "slow" { in "a"; accept "x" id="slow.1"; }
feature "fast" { in "a"; ` + implements + ` accept "y" id="fast.1"; }
feature "caller" { in "b"; calls "a.go"; accept "z" id="caller.1"; }
`
}

func implSystem(t *testing.T, implements string) (*project.System, []intent.Problem) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"intent/map.kdl":      implMap,
		"intent/features.kdl": implFeatures(implements),
		"targets/t.kdl":       implTarget,
	}
	for name, data := range files {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := project.Find(project.Args{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	problems, err := p.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range problems {
		if pr.Severity == intent.Error {
			t.Fatalf("the fixture does not validate: %v", problems)
		}
	}
	return p.Systems[0], problems
}

// TestImplementerNeeds is acceptance check 2 of P-188: a unit that calls an
// operation of a domain with features needs the implementer's unit and
// comes after it.
func TestImplementerNeeds(t *testing.T) {
	s, _ := implSystem(t, `implements "go";`)
	p, err := partition.Build(s.Map, s.Target("t"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.Unit("caller").Needs, " "); got != "fast" {
		t.Errorf("caller needs %q, want fast", got)
	}
	if got, want := names(p), "slow fast caller"; got != want {
		t.Errorf("units: got %q, want %q", got, want)
	}
	if got := strings.Join(p.Unit("fast").Implements, " "); got != "a.go" {
		t.Errorf("fast implements %q", got)
	}
}

// TestUnimplementedNeedsAll is check 3: with no implementer the caller
// needs every feature unit of the domain, and validate warns.
func TestUnimplementedNeedsAll(t *testing.T) {
	s, problems := implSystem(t, "")
	p, err := partition.Build(s.Map, s.Target("t"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.Unit("caller").Needs, " "); got != "slow fast" {
		t.Errorf("caller needs %q, want every unit of a", got)
	}
	found := false
	for _, pr := range problems {
		if pr.Code == "unimplemented-operation" && pr.Severity == intent.Warning && strings.Contains(pr.Msg, "a.go") {
			found = true
		}
	}
	if !found {
		t.Errorf("no unimplemented-operation warning naming a.go: %v", problems)
	}
}

// TestImplementsInUnit is check 5: the unit's implements line is written
// to the partition KDL, and the unit's inputs hash covers it.
func TestImplementsInUnit(t *testing.T) {
	with, _ := implSystem(t, `implements "go";`)
	without, _ := implSystem(t, "")
	pw, err := partition.Build(with.Map, with.Target("t"))
	if err != nil {
		t.Fatal(err)
	}
	pn, err := partition.Build(without.Map, without.Target("t"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pw.Encode("")), `implements "a.go"`) {
		t.Errorf("the partition does not carry the implements line:\n%s", pw.Encode(""))
	}
	if pw.Unit("fast").Inputs == pn.Unit("fast").Inputs {
		t.Error("the unit's inputs hash does not cover its implements line")
	}
	if pw.Unit("slow").Inputs != pn.Unit("slow").Inputs {
		t.Error("a unit that implements nothing changed its inputs hash")
	}
	back, problems, err := partition.Read(writeTemp(t, pw.Encode("")))
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	if got := strings.Join(back.Unit("fast").Implements, " "); got != "a.go" {
		t.Errorf("read back: fast implements %q", got)
	}
}
