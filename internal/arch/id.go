package arch

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"regexp"
	"strings"
	"sync"
	"time"
)

// An ID is a prefix, a hyphen and a version 7 UUID in lowercase
// (RFC 9562), such as ADR-0193a5f2-7c1e-7b3a-9c41-5d0e9c41e7b2. Its short
// form is the prefix and the last eight hex characters of the UUID.

var idPattern = regexp.MustCompile(`^([A-Z]+)-([0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12})$`)

// ParseID splits an ID into its prefix and its UUID. ok is false when the
// text is not a prefix and a lowercase version 7 UUID with the RFC variant,
// or the prefix is none of the kinds'.
func ParseID(id string) (prefix, uuid string, ok bool) {
	m := idPattern.FindStringSubmatch(id)
	if m == nil {
		return "", "", false
	}
	if _, known := kindOfPrefix(m[1]); !known {
		return "", "", false
	}
	return m[1], m[2], true
}

// Short returns the short form of an ID: its prefix and the last eight
// characters of the UUID. It returns id unchanged if id does not parse.
func Short(id string) string {
	p, u, ok := ParseID(id)
	if !ok {
		return id
	}
	return p + "-" + u[len(u)-8:]
}

var (
	mintMu   sync.Mutex
	mintMS   int64
	mintSeq  uint16
	mintTime = time.Now
)

// Mint returns a new ID for a node of the given kind. IDs minted by one
// process sort in the order they were minted: the 12 bits after the
// timestamp count up within one millisecond (RFC 9562, section 6.2,
// method 1). It returns false for a kind outside the set.
func Mint(kind string) (string, bool) {
	k, ok := kindOf(kind)
	if !ok {
		return "", false
	}
	return k.Prefix + "-" + mintUUID(), true
}

// A project is not a node, so its prefix is in no kind.
const projectPrefix = "PRJ"

// MintProjectID returns a new ID for a project.
func MintProjectID() string { return projectPrefix + "-" + mintUUID() }

// IsProjectID reports whether id is the ID of a project.
func IsProjectID(id string) bool {
	m := idPattern.FindStringSubmatch(id)
	return m != nil && m[1] == projectPrefix
}

// An exposed item is not a node either. Its ID is optional, and is what a link
// from another project names.
const exposurePrefix = "EXP"

// MintExposureID returns a new ID for an exposed item.
func MintExposureID() string { return exposurePrefix + "-" + mintUUID() }

// IsExposureID reports whether id is the ID of an exposed item.
func IsExposureID(id string) bool {
	m := idPattern.FindStringSubmatch(id)
	return m != nil && m[1] == exposurePrefix
}

func mintUUID() string {
	var u [16]byte
	var r [10]byte
	mustRead(r[:])

	mintMu.Lock()
	ms := mintTime().UnixMilli()
	switch {
	case ms > mintMS:
		mintMS = ms
		mintSeq = binary.BigEndian.Uint16(r[8:]) & 0x07ff // leave room to count up
	default:
		mintSeq++
		if mintSeq > 0x0fff {
			mintMS++
			mintSeq = 0
		}
	}
	ms, seq := mintMS, mintSeq
	mintMu.Unlock()

	u[0], u[1], u[2] = byte(ms>>40), byte(ms>>32), byte(ms>>24)
	u[3], u[4], u[5] = byte(ms>>16), byte(ms>>8), byte(ms)
	u[6] = 0x70 | byte(seq>>8)
	u[7] = byte(seq)
	copy(u[8:], r[:8])
	u[8] = 0x80 | u[8]&0x3f
	h := hex.EncodeToString(u[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func mustRead(b []byte) {
	if _, err := rand.Read(b); err != nil {
		panic("arch: no random bytes: " + err.Error())
	}
}

// endingMatches reports whether the ending, in any case and with or without
// the prefix, names the end of id. An ending with a prefix must have the
// prefix of id; the rest then must end the UUID.
func endingMatches(id, ending string) bool {
	prefix, uuid, ok := ParseID(id)
	if !ok || ending == "" {
		return false
	}
	e := strings.ToLower(ending)
	if i := strings.IndexByte(e, '-'); i > 0 {
		if k, known := kindOfPrefix(strings.ToUpper(e[:i])); known {
			return k.Prefix == prefix && e[i+1:] != "" && strings.HasSuffix(uuid, e[i+1:])
		}
	}
	return strings.HasSuffix(uuid, e)
}
