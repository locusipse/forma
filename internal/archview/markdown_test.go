package archview

import "testing"

func TestParagraphTextEscapesWhatStartsABlock(t *testing.T) {
	for in, want := range map[string]string{
		"plain text.":            "plain text.",
		"  two\n lines \n":       "two lines",
		"# heading":              `\# heading`,
		"> quote":                `\> quote`,
		"- item":                 `\- item`,
		"* item":                 `\* item`,
		"+ item":                 `\+ item`,
		"1. first":               `1\. first`,
		"12) first":              `12\) first`,
		"2024 was a year":        "2024 was a year",
		"```\ncode\n```":         "\\`\\`\\` code \\`\\`\\`",
		"a | b":                  `a \| b`,
		"<!-- c -->":             `\<!-- c --\>`,
		"[link](http://x)":       `\[link\](http://x)`,
		"~~~":                    `\~\~\~`,
		"===":                    `\===`,
		"first\n# not a heading": `first # not a heading`,
		`a \ b`:                  `a \\ b`,
		"":                       "",
	} {
		if got := paragraphText(in); got != want {
			t.Errorf("paragraphText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInlineTextKeepsALeadingMarkerAfterOtherText(t *testing.T) {
	if got, want := inlineText("# a\n- b"), "# a - b"; got != want {
		t.Errorf("inlineText = %q, want %q", got, want)
	}
}
