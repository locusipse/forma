package arch

import (
	"encoding/hex"
	"sort"
	"strings"
	"testing"
	"time"

	kdl "github.com/locusipse/kdl-go"
)

func uuidBytes(t *testing.T, id string) []byte {
	t.Helper()
	_, u, ok := ParseID(id)
	if !ok {
		t.Fatalf("%q does not parse", id)
	}
	b, err := hex.DecodeString(strings.ReplaceAll(u, "-", ""))
	if err != nil || len(b) != 16 {
		t.Fatalf("%q: %v", id, err)
	}
	return b
}

// A minted ID is a version 7 UUID with the RFC variant, in lowercase, with
// the prefix of its kind, and carries the time it was minted.
func TestCheck7MintIsVersion7(t *testing.T) {
	before := time.Now().UnixMilli()
	id, ok := Mint("decision")
	after := time.Now().UnixMilli()
	if !ok || !strings.HasPrefix(id, "ADR-") {
		t.Fatalf("%q %v", id, ok)
	}
	if strings.ToLower(id[4:]) != id[4:] {
		t.Errorf("the UUID is not lowercase: %s", id)
	}
	b := uuidBytes(t, id)
	if b[6]>>4 != 7 {
		t.Errorf("version %d", b[6]>>4)
	}
	if b[8]>>6 != 0b10 {
		t.Errorf("variant bits %02b", b[8]>>6)
	}
	var ms int64
	for _, x := range b[:6] {
		ms = ms<<8 | int64(x)
	}
	// A burst of ids in one millisecond carries the counter into the next
	// millisecond, so the stamp may run a little ahead of the clock.
	if ms < before || ms > after+1000 {
		t.Errorf("timestamp %d outside %d..%d", ms, before, after)
	}
	if len(id) != len("ADR-")+36 {
		t.Errorf("length %d", len(id))
	}
}

// IDs minted in turn sort in the order they were minted, within one
// millisecond and across them, and none repeats.
func TestCheck7MintSortsByTime(t *testing.T) {
	var ids []string
	for i := 0; i < 5000; i++ {
		id, _ := Mint("library")
		ids = append(ids, id)
		if i%1000 == 999 {
			time.Sleep(2 * time.Millisecond)
		}
	}
	if !sort.StringsAreSorted(ids) {
		t.Error("ids do not sort in mint order")
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] == ids[i-1] {
			t.Fatalf("repeated id %s", ids[i])
		}
	}
}

func TestCheck7MintWithClockStepsBack(t *testing.T) {
	mintMu.Lock()
	savedTime, savedMS, savedSeq := mintTime, mintMS, mintSeq
	mintMu.Unlock()
	defer func() {
		mintMu.Lock()
		mintTime, mintMS, mintSeq = savedTime, savedMS, savedSeq
		mintMu.Unlock()
	}()
	now := time.Unix(1_900_000_000, 0)
	mintTime = func() time.Time { return now }
	a, _ := Mint("service")
	now = now.Add(-time.Hour)
	b, _ := Mint("service")
	if a >= b {
		t.Errorf("a clock that steps back must not order ids backwards: %s %s", a, b)
	}
}

func TestCheck7ParseAndShort(t *testing.T) {
	id := "ADR-01a27f55-3574-7406-b795-240fc5787d24"
	if p, u, ok := ParseID(id); !ok || p != "ADR" || u != "01a27f55-3574-7406-b795-240fc5787d24" {
		t.Errorf("%q %q %v", p, u, ok)
	}
	if got := Short(id); got != "ADR-c5787d24" {
		t.Errorf("short form %s", got)
	}
	for _, bad := range []string{"", "ADR", "ADR-1234", "adr-01a27f55-3574-7406-b795-240fc5787d24",
		"ADR-01A27F55-3574-7406-B795-240FC5787D24", "ADR-01a27f55-3574-4406-b795-240fc5787d24",
		"ADR-01a27f55-3574-7406-c795-240fc5787d24", "ZZZ-01a27f55-3574-7406-b795-240fc5787d24",
		"ADR-01a27f55-3574-7406-b795-240fc5787d24x"} {
		if _, _, ok := ParseID(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

const resolveGraph = `
node "core" kind="system" { invariant "x" }
node "pick" kind="decision" status="accepted" id="ADR-01a27f55-3574-7406-b795-240fc5787d24" { about "core" }
node "same-end" kind="decision" status="accepted" id="ADR-01a27f55-3574-7407-8123-aaaaaaaa7d24" { about "core" }
node "lib" kind="library" id="LIB-01a27f55-3574-7408-8123-bbbbbbbb7d24" { pattern "p" version="1"; invariant "x" }
node "other" kind="decision" status="accepted" id="ADR-01a27f55-3574-7409-8123-cccccccccccc" { about "core" }
`

func TestCheck7Resolve(t *testing.T) {
	g, problems := build(t, map[string]string{"atlas.kdl": resolveGraph})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	one := func(ending, name string) {
		t.Helper()
		got := g.ByEnding(ending)
		if len(got) != 1 || got[0].Name != name {
			t.Errorf("ending %q: want %s, got %v", ending, name, names(got))
		}
	}
	// the short form, with and without its prefix, in either case
	one("ADR-c5787d24", "pick")
	one("c5787d24", "pick")
	one("C5787D24", "pick")
	one("adr-c5787d24", "pick")
	// a longer ending
	one("240fc5787d24", "pick")
	one("b795-240fc5787d24", "pick")
	one("ADR-b795-240fc5787d24", "pick")
	one("ADR-01a27f55-3574-7406-b795-240fc5787d24", "pick")
	one("01a27f55-3574-7406-b795-240fc5787d24", "pick")
	one("cccc", "other")
	one("ADR-cccc", "other")

	// an ambiguous ending is refused: it finds every node it fits
	if got := g.ByEnding("7d24"); len(got) != 3 {
		t.Errorf("7d24 fits %v", names(got))
	}
	if _, err := g.Resolve("7d24"); err == nil || !strings.Contains(err.Error(), "ends 3 IDs") {
		t.Errorf("an ambiguous ending resolved: %v", err)
	}
	// the prefix narrows it
	one("ADR-aaaaaaaa7d24", "same-end")
	if got := g.ByEnding("LIB-7d24"); len(got) != 1 || got[0].Name != "lib" {
		t.Errorf("LIB-7d24: %v", names(got))
	}
	if got := g.ByEnding("ADR-7d24"); len(got) != 2 {
		t.Errorf("ADR-7d24: %v", names(got))
	}
	// none
	for _, e := range []string{"", "zzzz", "SVC-c5787d24", "c5787d2", "9c41e7b2"} {
		if got := g.ByEnding(e); len(got) != 0 {
			t.Errorf("%q found %v", e, names(got))
		}
	}
	// a name wins over an ending, and a dotted name or an ending resolves a reference
	if n, err := g.Resolve("pick"); err != nil || n.Name != "pick" {
		t.Errorf("%v %v", n, err)
	}
	if n, err := g.Resolve("c5787d24"); err != nil || n.Name != "pick" {
		t.Errorf("%v %v", n, err)
	}
}

func names(ns []*Node) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Name)
	}
	return out
}

// A reference by an ID ending is accepted wherever a reference is.
func TestCheck7ReferenceByEnding(t *testing.T) {
	_, problems := build(t, map[string]string{"atlas.kdl": resolveGraph + `
node "user" kind="proposal" status="open" { about "ADR-c5787d24"; cites "ADR-aaaaaaaa7d24" }
node "vague" kind="proposal" status="open" { about "7d24" }
`})
	if got := codes(problems, "error"); len(got) != 1 || got[0] != "unknown-reference" {
		t.Errorf("%v", problems)
	}
}

// fmt gives every node that lacks an id a new one and leaves the rest of
// the file as it was.
func TestCheck7FormatMintsMissingIDs(t *testing.T) {
	src := `// the top of the file

node   "core"  kind="system"   {   // a comment on the line
    invariant "x"
    /- node "ignored" kind="library"
    node "inner" kind="library" id="LIB-01a27f55-3574-7408-8123-bbbbbbbb7d24" {
        invariant "y"
    }
    node "newer"   kind="library"
}
node "widget" kind="widget"
node "done" kind="outside" id="OUT-01a27f55-3574-7409-8123-cccccccccccc"
`
	doc, err := kdl.ParseVersion([]byte(src), kdl.V2)
	if err != nil {
		t.Fatal(err)
	}
	res := Format(doc)
	if len(res.Assigned) != 2 {
		t.Fatalf("assigned %v", res.Assigned)
	}
	if !strings.HasPrefix(res.Assigned[0], "SYS-") || !strings.HasPrefix(res.Assigned[1], "LIB-") {
		t.Errorf("prefixes: %v", res.Assigned)
	}
	out := string(res.Out)
	for _, keep := range []string{"// the top of the file", `node   "core"  kind="system"`, "// a comment on the line", `/- node "ignored" kind="library"`,
		`id="LIB-01a27f55-3574-7408-8123-bbbbbbbb7d24"`, `id="OUT-01a27f55-3574-7409-8123-cccccccccccc"`, `node "widget" kind="widget"`} {
		if !strings.Contains(out, keep) {
			t.Errorf("fmt changed %q:\n%s", keep, out)
		}
	}
	for _, id := range res.Assigned {
		if !strings.Contains(out, `id="`+id+`"`) {
			t.Errorf("%s is not in the output", id)
		}
	}
	if strings.Contains(out, `"ignored" kind="library" id=`) || strings.Contains(out, `"widget" kind="widget" id=`) {
		t.Errorf("an id went to a node that should not get one:\n%s", out)
	}
	// a second run changes nothing
	doc2, err := kdl.ParseVersion(res.Out, kdl.V2)
	if err != nil {
		t.Fatal(err)
	}
	again := Format(doc2)
	if len(again.Assigned) != 0 || string(again.Out) != out {
		t.Errorf("fmt is not idempotent:\n%s\n--\n%s", out, again.Out)
	}
}

func TestCheck7IsGraphDoc(t *testing.T) {
	for src, want := range map[string]bool{
		`node "a" kind="system"`:    true,
		`/- node "a" kind="system"`: false,
		``:                          false,
		`system "a"`:                false,
		`node "a" kind="system"` + "\nfeature \"x\"": false,
	} {
		doc, err := kdl.ParseVersion([]byte(src), kdl.V2)
		if err != nil {
			t.Fatal(err)
		}
		if got := IsGraphDoc(doc); got != want {
			t.Errorf("%q: %v", src, got)
		}
	}
}
