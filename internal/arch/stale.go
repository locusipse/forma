package arch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// HashTree is the hash of everything in a folder: the names of its files
// relative to it and their bytes, folders and files in name order. Names
// that start with a dot, folders included, are left out, so a file a tool
// leaves behind does not change it. A symbolic link counts by its target and
// is not followed. Two folders with the same files have the same hash
// wherever they are.
func HashTree(dir string) (string, error) { return hashTree(dir, nil) }

// BuiltHash is the hash of a graph folder without its drops, proposals and
// questions, which nothing is built from: asking or answering one leaves the
// results of a runner and the plan current. It is what results, the eval data
// file, the plan, units and green carry. For a graph with none of them it is the
// HashTree of the folder.
func BuiltHash(graphDir string) (string, error) {
	return hashWithout(graphDir, dropPrefix, proposalPrefix, questionPrefix)
}

// ReadHash is the hash of the nodes a model reads to edit a graph: the folder
// without its drops and proposals. It holds edits, which may change a question,
// to the graph they were made for.
func ReadHash(graphDir string) (string, error) {
	return hashWithout(graphDir, dropPrefix, proposalPrefix)
}

// hashWithout is HashTree without the node folders whose ID has one of the
// prefixes.
func hashWithout(dir string, prefixes ...string) (string, error) {
	return hashTree(dir, func(rel string) bool {
		prefix, _, ok := ParseID(rel)
		return ok && slices.Contains(prefixes, prefix)
	})
}

// hashTree is HashTree without the folders that leaveOut names, by their path
// relative to dir.
func hashTree(dir string, leaveOut func(rel string) bool) (string, error) {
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
		case d.IsDir() && leaveOut != nil && leaveOut(rel):
			return fs.SkipDir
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
func (n *Node) Hash() (string, error) { return HashTree(n.Manifest.Dir) }

// Hash is the hash of the graph folder: every node's folder and the files
// that stand beside them, such as the placement.
func (g *Graph) Hash() (string, error) { return HashTree(g.Dir) }

// RecordHash is the hash of what a person reads to decide on a record: its
// folder, the name, kind and intent of each node it is about, and the folder of
// each decision that binds its answer. It changes when any of them does, and
// when a decision starts or stops binding it.
func (g *Graph) RecordHash(n *Node) (string, error) {
	return g.recordHash(n, map[*Node]string{})
}

// RecordHashes is the RecordHash of every record, by ID. A decision that binds
// many records is read once.
func (g *Graph) RecordHashes() (map[string]string, error) {
	out, decisions := map[string]string{}, map[*Node]string{}
	for _, n := range g.Nodes {
		if !n.IsRecord() {
			continue
		}
		h, err := g.recordHash(n, decisions)
		if err != nil {
			return nil, err
		}
		out[n.ID] = h
	}
	return out, nil
}

// recordHash keeps the hash of each decision's folder in decisions.
func (g *Graph) recordHash(n *Node, decisions map[*Node]string) (string, error) {
	folder, err := n.Hash()
	if err != nil {
		return "", err
	}
	read := []string{folder}
	for _, id := range n.Manifest.About {
		if t := g.byID[id]; t != nil {
			read = append(read, t.ID, t.Path, t.Kind, t.Manifest.Intent)
		}
	}
	for _, d := range g.DecisionsFor(n) {
		if decisions[d] == "" {
			if decisions[d], err = d.Hash(); err != nil {
				return "", err
			}
		}
		read = append(read, d.ID, decisions[d])
	}
	text, err := json.Marshal(read)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:]), nil
}
