package arch

import "testing"

func TestMessageSemantics(t *testing.T) {
	a := &Node{ID: "a", Kind: "feature", Manifest: &Manifest{Requires: []Requirement{{Node: "b", Uses: []Use{{Name: "send"}}}}}}
	b := &Node{ID: "b", Kind: "service", Manifest: &Manifest{Exposes: []Exposure{{Names: []string{"send", "other"}}}}}
	g := Graph{byID: map[string]*Node{"a": a, "b": b}}
	call := Message{ID: "ask", Kind: "call", From: "a", To: "b", Operation: "send"}
	reply := Message{ID: "answer", Kind: "reply", From: "b", To: "a", ReplyTo: "ask"}
	second, done := call, reply
	second.ID, done.ID, done.ReplyTo = "next", "done", "next"
	for _, messages := range [][]Message{{call, reply}, {call, reply, second, done}, {call, second, reply, done}} {
		a.Manifest.Sequences = []Scenario{{ID: "s", Title: "S", Parallel: true, Messages: messages}}
		if valid := len(g.checkDiagrams(a)) == 0; valid != (len(messages) == 4 && messages[1] == reply) {
			t.Fatal(messages)
		}
	}
	signal := call
	signal.Kind = "signal"
	for _, tc := range []struct {
		name     string
		messages []Message
		valid    bool
	}{
		{"pair", []Message{call, reply}, true},
		{"signal", []Message{signal}, true},
		{"unanswered", []Message{call}, false},
		{"orphan", []Message{reply}, false},
		{"reused id", []Message{signal, signal}, false},
		{"wrong direction", []Message{call, {ID: "bad", Kind: "reply", From: "a", To: "b", ReplyTo: "ask"}}, false},
		{"wrong correlation", []Message{call, {ID: "bad", Kind: "reply", From: "b", To: "a", ReplyTo: "no"}}, false},
		{"undeclared", []Message{{ID: "bad", Kind: "signal", From: "a", To: "b", Operation: "other"}}, false},
		{"unknown participant", []Message{{ID: "bad", Kind: "signal", From: "a", To: "x", Operation: "send"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.Manifest.Sequences = []Scenario{{ID: "s", Title: "S", Messages: tc.messages}}
			if ps := g.checkDiagrams(a); (len(ps) == 0) != tc.valid {
				t.Fatalf("unexpected diagnostics: %v", ps)
			}
		})
	}
}

func TestNestedFanOut(t *testing.T) {
	nodes := map[string]*Node{}
	for _, id := range []string{"a", "b", "c", "d"} {
		nodes[id] = &Node{ID: id, Kind: "service", Manifest: &Manifest{Exposes: []Exposure{{Names: []string{"check"}}}}}
	}
	nodes["a"].Kind = "feature"
	for _, from := range []string{"a", "b", "c"} {
		for _, to := range []string{"b", "c", "d"} {
			nodes[from].Manifest.Requires = append(nodes[from].Manifest.Requires, Requirement{Node: to, Uses: []Use{{Name: "check"}}})
		}
	}
	g := Graph{byID: nodes}
	pair := func(id, from, to string) []Message {
		return []Message{{ID: id, Kind: "call", From: from, To: to, Operation: "check"}, {ID: id + "-ok", Kind: "reply", ReplyTo: id, From: to, To: from}}
	}
	t.Run("ordered steps around forks", func(t *testing.T) {
		for _, tc := range []struct {
			name          string
			breakSequence func(*Scenario)
		}{
			{"valid", nil},
			{"missing group", func(s *Scenario) { s.Messages[2].FanOut = nil }},
			{"open call", func(s *Scenario) { s.Messages = append(s.Messages[:1], s.Messages[2:]...) }},
			{"wrong branch sender", func(s *Scenario) { s.Messages[2].FanOut.Messages[0].Sequence.Messages[0].From = "a" }},
			{"ambiguous branch", func(s *Scenario) { s.Messages[2].FanOut.Messages[0].FanOut = &FanOut{} }},
			{"duplicate group ID", func(s *Scenario) { s.Messages[2].ID = "inner" }},
			{"sequence on reply", func(s *Scenario) { s.Messages[1].Sequence = &BranchSequence{} }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				nested := Message{ID: "inner", Kind: "parallel", FanOut: &FanOut{Messages: append(pair("tax", "b", "c"), pair("discount", "b", "d")...)}}
				branches := append(pair("price", "a", "b"), pair("catalog", "a", "c")...)
				branches[0].Sequence = &BranchSequence{Messages: append(append(pair("load", "b", "c"), nested), pair("publish", "b", "d")...)}
				fork := Message{ID: "verify", Kind: "parallel", FanOut: &FanOut{Messages: branches}}
				s := Scenario{ID: "mixed", Title: "Mixed", Messages: append(append(pair("prepare", "a", "c"), fork), pair("finish", "a", "b")...)}
				if tc.breakSequence != nil {
					tc.breakSequence(&s)
				}
				nodes["a"].Manifest.Sequences = []Scenario{s}
				if ps := g.checkDiagrams(nodes["a"]); (len(ps) == 0) != (tc.breakSequence == nil) {
					t.Fatal(ps)
				}
			})
		}
	})
	for _, tc := range []struct {
		name   string
		mutate func(*Scenario)
	}{
		{"valid", nil},
		{"linear", func(s *Scenario) { s.Parallel = false }},
		{"one branch", func(s *Scenario) { s.Messages[0].FanOut.Messages = s.Messages[0].FanOut.Messages[:2] }},
		{"reply owns group", func(s *Scenario) { s.Messages[1].FanOut = s.Messages[0].FanOut }},
		{"wrong owner", func(s *Scenario) { m := s.Messages[0].FanOut.Messages; m[0].From = "a"; m[1].To = "a" }},
		{"cross group reply", func(s *Scenario) { s.Messages[0].FanOut.Messages[1].ReplyTo = "one" }},
		{"duplicate ID", func(s *Scenario) { m := s.Messages[0].FanOut.Messages; m[0].ID = "one"; m[1].ReplyTo = "one" }},
		{"undeclared", func(s *Scenario) { s.Messages[0].FanOut.Messages[0].FanOut.Messages[0].Operation = "missing" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Scenario{ID: "verify", Title: "Verify", Parallel: true, Messages: append(pair("one", "a", "b"), pair("two", "a", "c")...)}
			nested := append(pair("three", "b", "c"), pair("four", "b", "d")...)
			nested[0].FanOut = &FanOut{Messages: append(pair("five", "c", "b"), pair("six", "c", "d")...)}
			s.Messages[0].FanOut = &FanOut{Messages: nested}
			if tc.mutate != nil {
				tc.mutate(&s)
			}
			nodes["a"].Manifest.Sequences = []Scenario{s}
			if ps := g.checkDiagrams(nodes["a"]); (len(ps) == 0) != (tc.mutate == nil) {
				t.Fatal(ps)
			}
		})
	}
}

func TestChoiceAndLoop(t *testing.T) {
	a := &Node{ID: "a", Kind: "feature", Manifest: &Manifest{Requires: []Requirement{{Node: "b", Uses: []Use{{Name: "check"}}}}}}
	b := &Node{ID: "b", Kind: "service", Manifest: &Manifest{Exposes: []Exposure{{Names: []string{"check"}}}}}
	g := Graph{byID: map[string]*Node{"a": a, "b": b}}
	pair := func(id string) []Message {
		return []Message{{Kind: "call", ID: id, Operation: "check", From: "a", To: "b"}, {Kind: "reply", ID: id + "-ok", From: "b", To: "a", ReplyTo: id}}
	}
	for _, tc := range []struct {
		name   string
		change func(*Choice, *Loop)
	}{
		{"nested", nil},
		{"no choice", func(c *Choice, l *Loop) { c.Cases = c.Cases[:1] }},
		{"duplicate case", func(c *Choice, l *Loop) { c.Cases[1].ID = c.Cases[0].ID }},
		{"same guard", func(c *Choice, l *Loop) { c.Cases[1].Guard = " yes " }},
		{"duplicate message", func(c *Choice, l *Loop) { l.Messages = pair("accept") }},
		{"reversed bounds", func(c *Choice, l *Loop) { l.Min = 4 }},
		{"negative", func(c *Choice, l *Loop) { l.Min = -1 }},
		{"no iterations", func(c *Choice, l *Loop) { l.Max = 0 }},
		{"empty body", func(c *Choice, l *Loop) { l.Messages = nil }},
		{"wrong endpoint", func(c *Choice, l *Loop) { l.Messages[0].To = "missing" }},
		{"open call", func(c *Choice, l *Loop) { c.Cases[0].Messages = pair("accept")[:1] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loop := &Loop{Guard: "more", Max: 3, Messages: pair("item")}
			choice := &Choice{Cases: []Alternative{{ID: "auto", Guard: "yes", Messages: pair("accept")}, {ID: "manual", Guard: "no", Messages: []Message{{ID: "lines", Kind: "loop", Loop: loop}}}}}
			if tc.change != nil {
				tc.change(choice, loop)
			}
			a.Manifest.Sequences = []Scenario{{ID: "checkout", Title: "Checkout", Messages: []Message{{Kind: "alt", ID: "route", Choice: choice}}}}
			if ps := g.checkDiagrams(a); (len(ps) == 0) != (tc.change == nil) {
				t.Fatal(ps)
			}
		})
	}
}

func TestRetryContract(t *testing.T) {
	a := &Node{ID: "a", Kind: "feature", Manifest: &Manifest{Requires: []Requirement{{Node: "b", Uses: []Use{{Name: "check"}, {Name: "backup"}}}}}}
	b := &Node{ID: "b", Kind: "service", Manifest: &Manifest{Exposes: []Exposure{{Names: []string{"check", "backup", "unrequested"}}}}}
	g := Graph{byID: map[string]*Node{"a": a, "b": b}}
	for _, tc := range []struct {
		attempts       int
		recovery       string
		onReply, valid bool
	}{
		{2, "backup", false, true}, {3, "", false, true}, {1, "backup", false, false}, {2, "check", false, false}, {2, "unrequested", false, false}, {2, "missing", false, false}, {2, "backup", true, false},
	} {
		msgs := []Message{{ID: "call", Kind: "call", Operation: "check", From: "a", To: "b"}, {ID: "ok", Kind: "reply", ReplyTo: "call", From: "b", To: "a"}}
		i := 0
		if tc.onReply {
			i = 1
		}
		msgs[i].Retry = &Retry{MaxAttempts: tc.attempts, Recovery: tc.recovery}
		a.Manifest.Sequences = []Scenario{{ID: "check", Title: "Check", Messages: msgs}}
		if ps := g.checkDiagrams(a); (len(ps) == 0) != tc.valid {
			t.Fatalf("%+v: %v", tc, ps)
		}
	}
}

func TestCompensationContract(t *testing.T) {
	a := &Node{ID: "a", Kind: "feature", Manifest: &Manifest{Requires: []Requirement{{Node: "b", Uses: []Use{{Name: "check"}, {Name: "backup"}}}}}}
	b := &Node{ID: "b", Kind: "service", Manifest: &Manifest{Exposes: []Exposure{{Names: []string{"check", "backup", "unrequested"}}}}}
	g := Graph{byID: map[string]*Node{"a": a, "b": b}}
	for _, tc := range []struct {
		undo           string
		onReply, valid bool
		policy         *CompensationPolicy
	}{
		{"backup", false, true, nil}, {"check", false, false, nil}, {"unrequested", false, false, nil}, {"missing", false, false, nil}, {"backup", true, false, nil},
		{"backup", false, true, &CompensationPolicy{MaxAttempts: 2, ManualRetry: true}},
		{"backup", false, false, &CompensationPolicy{MaxAttempts: 0}},
		{"", false, false, &CompensationPolicy{MaxAttempts: 2}},
	} {
		msgs := []Message{{ID: "call", Kind: "call", Operation: "check", From: "a", To: "b"}, {ID: "ok", Kind: "reply", ReplyTo: "call", From: "b", To: "a"}}
		i := 0
		if tc.onReply {
			i = 1
		}
		msgs[i].Compensate = tc.undo
		msgs[i].CompensationPolicy = tc.policy
		a.Manifest.Sequences = []Scenario{{ID: "check", Title: "Check", Messages: msgs}}
		if ps := g.checkDiagrams(a); (len(ps) == 0) != tc.valid {
			t.Fatalf("%+v: %v", tc, ps)
		}
	}
}

func TestActivityControls(t *testing.T) {
	g := Graph{}
	for _, tc := range []struct {
		kind, second string
		valid        bool
	}{
		{"fork", "", true}, {"decision", "no", true}, {"decision", "yes", false}, {"decision", "", false}, {"final", "", false}, {"state", "", false}, {"join", "", false},
	} {
		b := &Behavior{Initial: "split", Steps: []Step{
			{ID: "split", Kind: tc.kind, Next: []Transition{{To: "a", Guard: "yes"}, {To: "b", Guard: tc.second}}},
			{ID: "a", Kind: "action", Next: []Transition{{To: "join"}}},
			{ID: "b", Next: []Transition{{To: "join"}}},
			{ID: "join", Kind: "join", Next: []Transition{{To: "end"}}},
			{ID: "end", Kind: "final"},
		}}
		n := &Node{ID: "n", Kind: "feature", Manifest: &Manifest{}}
		n.Manifest.Activity = b
		if ps := g.checkDiagrams(n); (len(ps) == 0) != tc.valid {
			t.Fatalf("%+v: %v", tc, ps)
		}
	}
}
