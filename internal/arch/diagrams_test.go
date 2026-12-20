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
