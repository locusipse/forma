package arch

import "testing"

func TestSetStatus(t *testing.T) {
	for _, c := range []struct {
		name, in, status, successor, want string
	}{
		{"indented", "{\n  \"kind\": \"question\",\n  \"status\": \"open\",\n  \"undo\": \"cheap\"\n}\n", "answered", "",
			"{\n  \"kind\": \"question\",\n  \"status\": \"answered\",\n  \"undo\": \"cheap\"\n}\n"},
		{"one line", `{"kind":"proposal","status":"open","about":["A"]}`, "rejected", "",
			`{"kind":"proposal","status":"rejected","about":["A"]}`},
		{"a successor goes after about", "{\n  \"status\": \"accepted\",\n  \"about\": [\n    \"A\"\n  ],\n  \"files\": []\n}\n", "superseded", "ADR-1",
			"{\n  \"status\": \"superseded\",\n  \"about\": [\n    \"A\"\n  ],\n  \"supersededBy\": \"ADR-1\",\n  \"files\": []\n}\n"},
		{"a successor goes after about on one line", `{"status":"accepted","about":["A"],"files":[]}`, "superseded", "ADR-1",
			`{"status":"superseded","about":["A"],"supersededBy":"ADR-1","files":[]}`},
		{"a successor already there is replaced", `{"status":"accepted","about":["A"],"supersededBy":"ADR-0"}`, "superseded", "ADR-1",
			`{"status":"superseded","about":["A"],"supersededBy":"ADR-1"}`},
		{"a value with an escape", `{"status":"open"}`, "a\"b", "", `{"status":"a\"b"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := SetStatus([]byte(c.in), c.status, c.successor, "", "")
			if err != nil || string(got) != c.want {
				t.Errorf("got %q (%v), want %q", got, err, c.want)
			}
		})
	}
	for name, in := range map[string]string{"not an object": `[1]`, "not JSON": `{`, "no change": `{"status":"open"}`} {
		status := "answered"
		if name == "no change" {
			status = "open"
		}
		if _, err := SetStatus([]byte(in), status, "", "", ""); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
