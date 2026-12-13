package diff_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/diff"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/testutil"
)

func load(t *testing.T, src string) *intent.Map {
	t.Helper()
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"map.kdl": src})
	m, problems, err := intent.LoadMap([]string{filepath.Join(dir, "map.kdl")})
	if err != nil || len(problems) > 0 {
		t.Fatalf("%v %v", problems, err)
	}
	return m
}

func lines(r *diff.Result) string {
	var out []string
	for _, c := range r.Changes {
		out = append(out, c.Kind+" "+c.Node+" "+c.Name+" "+c.Bump.String())
	}
	return strings.Join(out, "\n")
}

const v1 = `
system "s" {
    levels "a" "b"
    term "word" means="a word"
    term "note" means="a note"
    domain "dict" level="a" {
        exposes "dict.api" {
            op "check" { takes "word"; gives "word" }
            op "list" { gives "word" }
        }
        invariant "words are lower case" id="dict.inv1"
    }
    domain "ui" level="b" {
        uses "dict"
    }
    exports {
        op "dict.check"
        term "word"
    }
}
feature "lookup" {
    in "ui"
    calls "dict.check"
    accept "a known word is found" id="lookup.1"
}
feature "share" {
    in "ui"
    accept "a word can be shared" id="share.1"
}
`

func TestBumps(t *testing.T) {
	a := load(t, v1)
	cases := []struct {
		name, from, to, want string
		bump                 diff.Bump
	}{
		{"exported op changes", `op "check" { takes "word"; gives "word" }`, `op "check" { takes "word"; gives "note" }`, "changed op dict.check major", diff.Major},
		{"exported term changes", `means="a word"`, `means="any word"`, "changed term word major", diff.Major},
		{"export added", `term "word"
    }`, `term "word"
        term "note"
    }`, "added export term note minor", diff.Minor},
		{"export removed", `op "dict.check"
`, ``, "removed export op dict.check major", diff.Major},
		{"op not exported removed", `op "list" { gives "word" }`, ``, "removed op dict.list patch", diff.Patch},
		{"rule reworded", `a known word is found`, `a known word is found at once`, "changed rule lookup.1 patch", diff.Patch},
		{"feature parked", "feature \"share\" {", "/-feature \"share\" {", "parked feature share patch", diff.Patch},
	}
	for _, c := range cases {
		b := load(t, strings.Replace(v1, c.from, c.to, 1))
		r := diff.Compare(a, b)
		if got := lines(r); !strings.Contains(got, c.want) {
			t.Errorf("%s: no %q in\n%s", c.name, c.want, got)
		}
		if r.Bump != c.bump {
			t.Errorf("%s: bump %s, want %s", c.name, r.Bump, c.bump)
		}
	}
	if r := diff.Compare(a, a); len(r.Changes) != 0 {
		t.Errorf("a map compared with itself: %s", lines(r))
	}
	if r := diff.Compare(nil, a); !strings.Contains(lines(r), "added rule lookup.1") || !strings.Contains(lines(r), "added domain dict") {
		t.Errorf("from the empty map:\n%s", lines(r))
	}
}

func TestImpact(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	p, err := partition.Build(s.Map, s.Target("terminal-c"))
	if err != nil {
		t.Fatal(err)
	}
	r := diff.Compare(s.Map, s.Map)
	r.Impact([]*partition.Partition{p})
	if len(r.Units["terminal-c"]) != 0 {
		t.Errorf("no change, but units touched: %v", r.Units)
	}
	// a rule of place-mark changes
	m2 := *s.Map
	m2.Features = nil
	for _, f := range s.Map.Features {
		g := *f
		if f.Name == "place-mark" {
			g.Accepts = append([]intent.Rule{}, f.Accepts...)
			g.Accepts[0].Text += " now"
		}
		m2.Features = append(m2.Features, &g)
	}
	r = diff.Compare(s.Map, &m2)
	r.Impact([]*partition.Partition{p})
	if got := strings.Join(r.Units["terminal-c"], " "); got != "place-mark" {
		t.Errorf("units touched by a place-mark rule: %q", got)
	}
}
