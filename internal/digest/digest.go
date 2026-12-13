// Package digest computes the input hashes Forma records for generated
// files, so that a later run can tell whether its inputs changed.
package digest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
)

// Hash accumulates named parts. The same parts, added in any order, give
// the same sum.
type Hash struct {
	parts map[string][]byte
}

// New returns an empty hash.
func New() *Hash { return &Hash{parts: map[string][]byte{}} }

// Add adds a named part. Adding a name twice appends to it.
func (h *Hash) Add(name string, data []byte) *Hash {
	h.parts[name] = append(h.parts[name], data...)
	return h
}

// AddString adds a named string part.
func (h *Hash) AddString(name, s string) *Hash { return h.Add(name, []byte(s)) }

// Sum returns "sha256:" and the hex digest of the parts, sorted by name,
// each framed by its length so that no two sets of parts collide.
func (h *Hash) Sum() string {
	names := make([]string, 0, len(h.parts))
	for n := range h.parts {
		names = append(names, n)
	}
	sort.Strings(names)
	s := sha256.New()
	for _, n := range names {
		fmt.Fprintf(s, "%d:%s%d:", len(n), n, len(h.parts[n]))
		s.Write(h.parts[n])
	}
	return "sha256:" + hex.EncodeToString(s.Sum(nil))
}

// Bytes returns "sha256:" and the hex digest of data.
func Bytes(data []byte) string {
	s := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(s[:])
}

// Reader hashes everything r yields.
func Reader(r io.Reader) (string, error) {
	s := sha256.New()
	if _, err := io.Copy(s, r); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(s.Sum(nil)), nil
}
