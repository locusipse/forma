package arch

import (
	"encoding/hex"
	"sort"
	"strings"
	"testing"
	"time"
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
