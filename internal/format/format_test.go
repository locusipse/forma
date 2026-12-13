package format

import (
	"testing"

	kdl "github.com/locusipse/kdl-go"
)

func TestAssignsIDs(t *testing.T) {
	src := `// Features.
feature "play" {
    in "ui"
    accept "first" id="play.1"
    accept "second"
    accept "third"   // a note
}

/-feature "old" {
    accept "parked" id="old.4"
}

feature "old" {
    accept "new"
}

system "s" {
    policy "rejections" applies="all" {
        must "say why"
    }
    domain "rules" {
        invariant "one"
        invariant "two" id="rules.inv3"
        quality "fast" measure="ms" limit="1"
    }
}
`
	want := `// Features.
feature "play" {
    in "ui"
    accept "first" id="play.1"
    accept "second" id="play.2"
    accept "third" id="play.3" // a note
}

/-feature "old" {
    accept "parked" id="old.4"
}

feature "old" {
    accept "new" id="old.5"
}

system "s" {
    policy "rejections" applies="all" {
        must "say why" id="rejections.1"
    }
    domain "rules" {
        invariant "one" id="rules.inv4"
        invariant "two" id="rules.inv3"
        quality "fast" measure="ms" limit="1" id="rules.q1"
    }
}
`
	doc, err := kdl.ParseVersion([]byte(src), kdl.V2)
	if err != nil {
		t.Fatal(err)
	}
	res := Source(doc)
	if string(res.Out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", res.Out, want)
	}
	if len(res.Assigned) != 6 {
		t.Errorf("assigned %v", res.Assigned)
	}
	again, _ := kdl.ParseVersion(res.Out, kdl.V2)
	if out := Source(again); string(out.Out) != want || len(out.Assigned) != 0 {
		t.Errorf("fmt is not stable:\n%s", out.Out)
	}
}
