package arch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// HashTree is the hash of everything in a folder: the names of its files
// relative to it and their bytes, folders and files in name order. Names
// that start with a dot, folders included, are left out, so a file a tool
// leaves behind does not change it. A symbolic link counts by its target and
// is not followed. Two folders with the same files have the same hash
// wherever they are.
func HashTree(dir string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		if isHidden(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			fmt.Fprintf(h, "d\x00%s\x00", rel)
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "l\x00%s\x00%d\x00%s", rel, len(target), target)
		default:
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "f\x00%s\x00%d\x00", rel, len(b))
			h.Write(b)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("hash %s: %w", dir, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Hash is the hash of the node's folder: its manifest and every file in it.
// A change to anything in the folder changes it, and so makes the node stale.
func (n *FolderNode) Hash() (string, error) { return HashTree(n.Manifest.Dir) }

// Hash is the hash of the graph folder: every node's folder and the files
// that stand beside them, such as the placement.
func (g *FolderGraph) Hash() (string, error) { return HashTree(g.Dir) }
