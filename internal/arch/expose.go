package arch

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/atomicfile"
)

// MintItemID gives the entry of the node's exposes that has the name an ID, and
// returns it. An entry that has one keeps it, and minted is false. Every byte of
// the manifest but the new key stays.
func MintItemID(n *Node, name string) (id string, minted bool, err error) {
	at := -1
	for i, ex := range n.Manifest.Exposes {
		if slices.Contains(ex.Names, name) {
			if at >= 0 {
				return "", false, fmt.Errorf("%q exposes %q in two entries", n.Path, name)
			}
			at = i
		}
	}
	if at < 0 {
		var names []string
		for _, ex := range n.Manifest.Exposes {
			names = append(names, ex.Names...)
		}
		if len(names) == 0 {
			return "", false, fmt.Errorf("%q exposes nothing", n.Path)
		}
		return "", false, fmt.Errorf("%q does not expose %q; it exposes %s", n.Path, name, strings.Join(names, ", "))
	}
	if id := n.Manifest.Exposes[at].ID; id != "" {
		return id, false, nil
	}
	raw, err := os.ReadFile(n.File())
	if err != nil {
		return "", false, fmt.Errorf("read %s: %w", n.File(), err)
	}
	id = MintExposureID()
	next, err := insertItemID(raw, at, id)
	if err != nil {
		return "", false, fmt.Errorf("%s: %w", n.File(), err)
	}
	if err := atomicfile.Write(n.File(), next); err != nil {
		return "", false, err
	}
	n.Manifest.Exposes[at].ID = id
	return id, true, nil
}

// insertItemID writes the ID into entry at of the manifest's exposes.
func insertItemID(raw []byte, at int, id string) ([]byte, error) {
	start, end, err := element(raw, "exposes", at)
	if err != nil {
		return nil, err
	}
	entry, ok := insertID(raw[start:end], id)
	if !ok {
		return nil, errors.New("an exposes entry has no key to put an ID before")
	}
	return splice(raw, start, end, entry), nil
}
