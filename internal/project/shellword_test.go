package project

import "testing"

func TestShellWordQuotesWhateverAShellWouldRead(t *testing.T) {
	for in, want := range map[string]string{
		"demo":                  "demo",
		"/tmp/a.b_c-d/é":        "/tmp/a.b_c-d/é",
		"":                      "''",
		"-x":                    "'-x'",
		"a b":                   "'a b'",
		"d$(touch${IFS}pwn);e":  "'d$(touch${IFS}pwn);e'",
		"it's":                  `'it'\''s'`,
		"a\nb":                  "'a\nb'",
		"a=b":                   "'a=b'",
		"~root":                 "'~root'",
		"/tmp/x;rm -rf y/graph": "'/tmp/x;rm -rf y/graph'",
	} {
		if got := ShellWord(in); got != want {
			t.Errorf("ShellWord(%q) = %s, want %s", in, got, want)
		}
	}
}
