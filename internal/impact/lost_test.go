package impact

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

const (
	sqliteID = "ADR-01a27f60-0000-7000-8000-000000000008"
	moneyID  = "ADR-01a27f60-0000-7000-8000-00000000000a"
	reportID = "ADR-01a27f60-0000-7000-8000-00000000000b"
	plainID  = "ADR-01a27f60-0000-7000-8000-000000000009"
)

// ruleList is the lost rules as "kind: text (node name)".
func ruleList(r Report) []string {
	out := []string{}
	for _, l := range r.LostRules {
		out = append(out, l.Kind+": "+l.Text+" ("+l.Node.Name+")")
	}
	return out
}

// compareFrom prepares the base with setup, makes the current graph from a
// copy of it, changes that with change, and compares them.
func compareFrom(t *testing.T, setup, change func(dir string)) Report {
	t.Helper()
	base := testutil.Copy(t, shop)
	setup(base)
	cur := testutil.Copy(t, base)
	change(cur)
	return mustCompare(t, base, cur)
}

// withRules gives the catalog one rule of each kind the graph's manifest can
// hold; the shop's decisions and promise are there already.
func withRules(t *testing.T) func(dir string) {
	return func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) {
			m["invariants"] = []any{"A price is never negative."}
			m["accept"] = []any{map[string]any{"name": "find a thing", "given": []any{"a catalog"}, "when": []any{"a thing is looked up"}, "then": []any{"it is found"}}}
			m["exposes"] = []any{
				map[string]any{"names": []any{"lookup"}, "promise": "A lookup returns the item or nothing."},
				map[string]any{"names": []any{"search"}, "promise": "A search returns at most fifty items.",
					"budget": map[string]any{"measure": "time of one search", "under": "20 ms"}, "fails": []any{"TooMany"}},
				map[string]any{"names": []any{"TooMany"}},
			}
		})
	}
}

// Every kind of rule is reported when the current graph no longer states it,
// with its kind, its text and the node that stated it.
func TestLostRulesOfEachKind(t *testing.T) {
	rep := compareFrom(t, withRules(t), func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) {
			delete(m, "invariants")
			delete(m, "accept")
			m["exposes"] = []any{map[string]any{"names": []any{"lookup"}}}
		})
		// the accepted decision about the orders is reworded; the one about the money is left alone
		if err := os.WriteFile(filepath.Join(dir, sqliteID, "reason.md"), []byte("Orders live in a server.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	want := []string{
		"accept: find a thing: given a catalog; when a thing is looked up; then it is found (store.catalog)",
		"budget: time of one search under 20 ms (store.catalog)",
		"fails: TooMany (store.catalog)",
		"invariant: A price is never negative. (store.catalog)",
		"promise: A lookup returns the item or nothing. (store.catalog)",
		"promise: A search returns at most fifty items. (store.catalog)",
		"term: TooMany (store.catalog)",
		"term: search (store.catalog)",
		"decision: Orders live in one SQLite file. It keeps the shop to one process. (store.orders-in-sqlite)",
	}
	got := ruleList(rep)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("lost rules\n got %q\nwant %q", got, want)
	}
	for _, l := range rep.LostRules {
		if l.Node.ID == "" || l.Node.Kind == "" {
			t.Errorf("a lost rule names its node without an ID or kind: %+v", l)
		}
	}
}

// A graph that keeps everything loses nothing, and the report is empty.
func TestLostRulesNoneWhenNothingChanges(t *testing.T) {
	rep := compareFrom(t, withRules(t), func(string) {})
	if len(rep.LostRules) != 0 || !rep.Empty() {
		t.Errorf("an unchanged graph loses %q", ruleList(rep))
	}
	if rep.LostRules == nil {
		t.Error("the list is nil, not empty: the JSON would say null")
	}
}

// A rule that moved to the parent is kept, whatever node states it now.
func TestLostRulesMovedToTheParentAreKept(t *testing.T) {
	rep := compareFrom(t, withRules(t), func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) {
			delete(m, "invariants")
			delete(m, "accept")
		})
		editJSON(t, dir, sysID, func(m map[string]any) {
			m["invariants"] = []any{"A price is never negative."}
			m["accept"] = []any{map[string]any{"name": "find a thing", "given": []any{"a catalog"}, "when": []any{"a thing is looked up"}, "then": []any{"it is found"}}}
		})
	})
	if got := ruleList(rep); len(got) != 0 {
		t.Errorf("rules moved to the parent are lost: %q", got)
	}
	if len(rep.Nodes.Changed) != 2 {
		t.Errorf("both nodes changed: %+v", rep.Nodes.Changed)
	}
}

// A rule is the same rule with its spacing ignored, and a different one when
// it is reworded: the old text is lost, and the new one is not reported.
func TestLostRulesSpacingIgnoredRewordingLoses(t *testing.T) {
	rep := compareFrom(t, withRules(t), func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) {
			m["invariants"] = []any{"A  price\nis never   negative. "}
			m["accept"] = []any{map[string]any{"name": "find a thing quickly", "given": []any{"a catalog"}, "when": []any{"x"}, "then": []any{"y"}}}
		})
	})
	if got, want := ruleList(rep), []string{"accept: find a thing: given a catalog; when a thing is looked up; then it is found (store.catalog)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("lost\n got %q\nwant %q", got, want)
	}
}

// The same text of another kind does not keep a rule.
func TestLostRulesKindMatters(t *testing.T) {
	rep := compareFrom(t, withRules(t), func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) {
			delete(m, "invariants")
			m["accept"] = []any{map[string]any{"name": "A price is never negative.", "given": []any{"a"}, "when": []any{"b"}, "then": []any{"c"}}}
		})
	})
	got := ruleList(rep)
	if !contains(got, "invariant: A price is never negative. (store.catalog)") || !contains(got, "accept: find a thing: given a catalog; when a thing is looked up; then it is found (store.catalog)") {
		t.Errorf("lost %q: an accept line must not keep an invariant", got)
	}
}

// A budget is its measure and its limit: loosening the limit loses the rule
// as it was, and the new one is not reported. A limit written with other
// spacing is the same limit.
func TestLostRulesBudgetLimitIsPartOfTheRule(t *testing.T) {
	loosen := func(under string) Report {
		return compareFrom(t, withRules(t), func(dir string) {
			editJSON(t, dir, catID, func(m map[string]any) {
				ex := m["exposes"].([]any)[1].(map[string]any)
				ex["budget"] = map[string]any{"measure": "time of one search", "under": under}
			})
		})
	}
	if got, want := ruleList(loosen("1 s")), []string{"budget: time of one search under 20 ms (store.catalog)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a loosened limit\n got %q\nwant %q", got, want)
	}
	if got := ruleList(loosen("20  ms")); len(got) != 0 {
		t.Errorf("a limit written with other spacing is lost: %q", got)
	}
}

// An accept line is its name, given, when and then: changing what it checks
// loses the line as it was, even under the same name; spacing alone does not.
func TestLostRulesAcceptBodyIsPartOfTheRule(t *testing.T) {
	line := func(then string) map[string]any {
		return map[string]any{"name": "find a thing", "given": []any{"a catalog"}, "when": []any{"a thing is looked up"}, "then": []any{then}}
	}
	change := func(then string) Report {
		return compareFrom(t, withRules(t), func(dir string) {
			editJSON(t, dir, catID, func(m map[string]any) { m["accept"] = []any{line(then)} })
		})
	}
	want := []string{"accept: find a thing: given a catalog; when a thing is looked up; then it is found (store.catalog)"}
	if got := ruleList(change("it is not found")); !reflect.DeepEqual(got, want) {
		t.Errorf("a changed then\n got %q\nwant %q", got, want)
	}
	if got := ruleList(change("it  is\nfound")); len(got) != 0 {
		t.Errorf("spacing in a then is lost: %q", got)
	}
	// the same line moved to the parent is kept
	rep := compareFrom(t, withRules(t), func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) { delete(m, "accept") })
		editJSON(t, dir, sysID, func(m map[string]any) { m["accept"] = []any{line("it is found")} })
	})
	if got := ruleList(rep); len(got) != 0 {
		t.Errorf("a moved accept line is lost: %q", got)
	}
}

// An accept name that ends in a full stop is followed by its given without a
// second punctuation mark.
func TestLostRulesAcceptNameEndingInAStop(t *testing.T) {
	rep := compareFrom(t, func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) {
			m["accept"] = []any{map[string]any{"name": "A thing is found.", "given": []any{"a catalog"}, "when": []any{"it is looked up"}, "then": []any{"it is found"}}}
		})
	}, func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) { delete(m, "accept") })
	})
	want := []string{"accept: A thing is found. given a catalog; when it is looked up; then it is found (store.catalog)"}
	if got := ruleList(rep); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// The rules of a removed node are lost, with the node as the base names it;
// those of an edited node are lost too.
func TestLostRulesRemovedAndEditedNodes(t *testing.T) {
	rep := compareFrom(t,
		func(dir string) {
			editJSON(t, dir, catID, func(m map[string]any) { m["invariants"] = []any{"A price is never negative."} })
			editJSON(t, dir, billID, func(m map[string]any) { m["invariants"] = []any{"A bill is paid once."} })
		},
		func(dir string) {
			editJSON(t, dir, catID, func(m map[string]any) { delete(m, "invariants") })
			// the node that states the rule is removed; the question about it goes with it
			for _, id := range []string{billID, qID} {
				if err := os.RemoveAll(filepath.Join(dir, id)); err != nil {
					t.Fatal(err)
				}
			}
		})
	want := []string{"invariant: A bill is paid once. (store.billing)", "invariant: A price is never negative. (store.catalog)"}
	if got := ruleList(rep); !reflect.DeepEqual(got, want) {
		t.Errorf("lost\n got %q\nwant %q", got, want)
	}
	if got := rep.LostRules[0].Node.ID; got != billID {
		t.Errorf("the removed node is named by %s", got)
	}
	if got := rep.LostRules[0].Node.Kind; got != "service" {
		t.Errorf("kind %s", got)
	}
}

// A rule stated on two nodes of the base is kept while one of them still says it.
func TestLostRulesStatedTwiceKeptWhileOneRemains(t *testing.T) {
	rep := compareFrom(t,
		func(dir string) {
			for _, id := range []string{catID, ordID} {
				editJSON(t, dir, id, func(m map[string]any) { m["invariants"] = []any{"Money is counted in cents."} })
			}
		},
		func(dir string) {
			editJSON(t, dir, catID, func(m map[string]any) { delete(m, "invariants") })
		})
	if got := ruleList(rep); len(got) != 0 {
		t.Errorf("lost %q", got)
	}
}

// Only an accepted decision is a rule: a superseded one binds nothing, so
// its text is no rule; an accepted one that becomes superseded is lost, unless
// another accepted decision says the same.
func TestLostRulesDecisions(t *testing.T) {
	supersede := func(m map[string]any) {
		m["status"] = "superseded"
		m["supersededBy"] = moneyID
	}
	rep := compareFrom(t, func(string) {}, func(dir string) {
		// the report format decision is superseded by the money one
		editJSON(t, dir, reportID, supersede)
		// a superseded one that is reworded loses nothing
		if err := os.WriteFile(filepath.Join(dir, plainID, "reason.md"), []byte("Rewritten.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	got := ruleList(rep)
	if len(got) != 1 || !strings.HasPrefix(got[0], "decision: ") || !strings.HasSuffix(got[0], "(store.report-format)") {
		t.Errorf("lost %q, want the report-format decision only", got)
	}

	// the same text stated by another accepted decision keeps it
	rep = compareFrom(t, func(string) {}, func(dir string) {
		editJSON(t, dir, reportID, supersede)
		text, err := os.ReadFile(filepath.Join(dir, reportID, "reason.md"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, moneyID, "reason.md"), append([]byte("  "), text...), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if got := ruleList(rep); len(got) != 1 || !strings.HasSuffix(got[0], "(store.money-in-cents)") {
		// the money decision's own text was replaced, so that one is lost and the report format's is kept
		t.Errorf("lost %q, want the money-in-cents decision only", got)
	}
}

// Rules come out in a fixed order, by node name and then kind and text, so
// the same two graphs give the same report.
func TestLostRulesAreSorted(t *testing.T) {
	rep := compareFrom(t, withRules(t), func(dir string) {
		editJSON(t, dir, catID, func(m map[string]any) {
			delete(m, "invariants")
			delete(m, "accept")
			m["exposes"] = []any{map[string]any{"names": []any{"lookup"}}}
		})
		if err := os.RemoveAll(filepath.Join(dir, billID)); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(dir, qID)); err != nil {
			t.Fatal(err)
		}
	})
	got := ruleList(rep)
	again := ruleList(rep)
	if !reflect.DeepEqual(got, again) {
		t.Fatal("not stable")
	}
	for i := 1; i < len(rep.LostRules); i++ {
		a, b := rep.LostRules[i-1], rep.LostRules[i]
		if a.Node.Name > b.Node.Name || (a.Node.Name == b.Node.Name && a.Node.ID == b.Node.ID && a.Kind > b.Kind) {
			t.Errorf("out of order: %v then %v", a, b)
		}
	}
}

func TestReportVersionIsTwo(t *testing.T) {
	if ReportVersion != 2 {
		t.Errorf("the lost rules are in version 2, not %d", ReportVersion)
	}
}
