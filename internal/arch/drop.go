package arch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/diag"
)

const (
	dropPrefix = "DROP"
	textFile   = "text.md" // the prose of a record the program writes
)

// ErrDrop is why a text or a name cannot be a drop.
var ErrDrop = errors.New("it is not dropped")

// nodeName is what the manifest's schema takes as a name.
var nodeName = regexp.MustCompile(`^[^.\s](?:[^.\x00-\x1f]*[^.\s])?$`)

// A dropManifest is the manifest of a new drop, its keys in the order they are
// written.
type dropManifest struct {
	Forma   string         `json:"forma"`
	Version int            `json:"version"`
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Name    string         `json:"name"`
	Parent  string         `json:"parent"`
	Status  string         `json:"status"`
	SHA256  string         `json:"sha256"`
	Files   []ManifestFile `json:"files"`
}

// A productManifest is the manifest of a product node that has only its name.
type productManifest struct {
	Forma   string         `json:"forma"`
	Version int            `json:"version"`
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Name    string         `json:"name"`
	Files   []ManifestFile `json:"files"`
}

// StartWithDrop makes the graph of a project that has none: root/graph, with a
// product node named product and the text as its first drop (see AddDrop). The
// folder appears whole or not at all. It returns the graph folder with the
// drop's ID and name.
func StartWithDrop(root, product, name, from string, text []byte) (dir, id, named string, err error) {
	if !nodeName.MatchString(product) {
		return "", "", "", fmt.Errorf("%q cannot be the product's name, which has no dot, no control character and no space at either end: %w", product, ErrDrop)
	}
	draft, err := os.MkdirTemp(root, ".graph-*")
	if err != nil {
		return "", "", "", fmt.Errorf("write the graph: %w", err)
	}
	defer os.RemoveAll(draft)
	prod, _ := Mint(ProductKind)
	manifest, err := json.MarshalIndent(productManifest{
		Forma: "node", Version: 1, ID: prod, Kind: ProductKind, Name: product, Files: []ManifestFile{},
	}, "", "  ")
	if err != nil {
		return "", "", "", err
	}
	if err := os.Mkdir(filepath.Join(draft, prod), 0o755); err != nil {
		return "", "", "", fmt.Errorf("write the graph: %w", err)
	}
	if err := os.WriteFile(filepath.Join(draft, prod, NodeManifestFile), append(manifest, '\n'), 0o644); err != nil {
		return "", "", "", fmt.Errorf("write the graph: %w", err)
	}
	g, _, err := Load(draft)
	if err != nil {
		return "", "", "", err
	}
	if id, named, err = g.AddDrop(name, from, text); err != nil {
		return "", "", "", err
	}
	if err := os.Chmod(draft, 0o755); err != nil {
		return "", "", "", fmt.Errorf("write the graph: %w", err)
	}
	dir = filepath.Join(root, "graph")
	if err := os.Rename(draft, dir); err != nil {
		return "", "", "", fmt.Errorf("write the graph: %w", err)
	}
	return dir, id, named, nil
}

// AddDrop writes a new drop under the product, holding text byte for byte, and
// returns its ID and its name. With an empty name it is named after from, a
// file's name, and with neither after its ID; a name taken from a file gets a
// number when another node has it. The graph may have problems elsewhere: a
// person can always put something in the inbox. The folder appears whole or not
// at all.
func (g *Graph) AddDrop(name, from string, text []byte) (id, named string, err error) {
	product := g.root()
	switch {
	case product == nil:
		return "", "", fmt.Errorf("the graph has no readable product node for a drop to be under: %w", ErrDrop)
	case !utf8.Valid(text):
		return "", "", fmt.Errorf("the text is not UTF-8: %w", ErrDrop)
	case strings.TrimSpace(string(text)) == "":
		return "", "", fmt.Errorf("the text is empty: %w", ErrDrop)
	}
	id, _ = Mint(DropKind)
	if name != "" {
		if !nodeName.MatchString(name) {
			return "", "", fmt.Errorf("%q cannot be a name, which has no dot, no control character and no space at either end: %w", name, ErrDrop)
		}
		if other := g.byPath[name]; other != nil {
			return "", "", fmt.Errorf("the name %q is already used by %s: %w", name, other.ID, ErrDrop)
		}
	} else {
		base := nameFromFile(from)
		if base == "" {
			base = strings.ToLower(Short(id))
		}
		name = base
		for i := 2; g.byPath[name] != nil; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
	}
	m := dropManifest{
		Forma: "node", Version: 1, ID: id, Kind: DropKind, Name: name, Parent: product.ID, Status: StatusNew,
		SHA256: textSum(text), Files: []ManifestFile{{Path: textFile, Type: "prose"}},
	}
	if err := g.addFolder(id, m, []folderFile{{textFile, text}}); err != nil {
		return "", "", fmt.Errorf("write the drop: %w", err)
	}
	return id, name, nil
}

type folderFile struct {
	name string
	data []byte
}

// addFolder writes a new node's folder, whole or not at all.
func (g *Graph) addFolder(id string, manifest any, files []folderFile) error {
	m, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	// a name that starts with a dot is not read as a node
	draft, err := os.MkdirTemp(g.Dir, ".new-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(draft)
	for _, f := range append(files, folderFile{NodeManifestFile, append(m, '\n')}) {
		if err := os.WriteFile(filepath.Join(draft, f.name), f.data, 0o644); err != nil {
			return err
		}
	}
	if err := os.Chmod(draft, 0o755); err != nil {
		return err
	}
	return os.Rename(draft, filepath.Join(g.Dir, id))
}

// nameFromFile makes a node's name of a file's: without its extension, with a
// hyphen for each character a name cannot have.
func nameFromFile(file string) string {
	if file == "" {
		return ""
	}
	base := filepath.Base(file)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = strings.Map(func(r rune) rune {
		if r == '.' || r < 0x20 || r == utf8.RuneError {
			return '-'
		}
		return r
	}, base)
	base = strings.TrimSpace(strings.Trim(base, "-"))
	if !nodeName.MatchString(base) {
		return ""
	}
	return base
}

func textSum(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

// dropProblems checks that a drop has its one text and that nobody edited it: a
// drop is kept word for word, and what is drafted from it names its lines.
func dropProblems(n *Node) []diag.Problem {
	files := n.Manifest.Files
	if len(files) != 1 || files[0].Type != "prose" {
		return []diag.Problem{fileErr(n.File(), "files", "record-template", "a drop has one file, of type prose, that holds its text")}
	}
	text, err := n.Prose()
	if err != nil {
		return nil // reported as a file that is missing
	}
	if textSum([]byte(text)) != n.Manifest.SHA256 {
		return []diag.Problem{fileErr(filepath.Join(n.Manifest.Dir, filepath.FromSlash(files[0].Path)), "", "edited-drop",
			"the text is not what was dropped (its sha256 differs from the manifest's): a drop is never edited, so put the text back or add a new drop; a tool that rewrites line endings changes it too")}
	}
	at := 0
	for i, s := range n.Manifest.Unplaced {
		if s.First <= at || s.Last < s.First || s.Last > len(DropLines(text)) {
			return []diag.Problem{fileErr(n.File(), fmt.Sprintf("unplaced[%d]", i), "record-template", "lines %d to %d are not lines of the drop after those before them", s.First, s.Last)}
		}
		at = s.Last
	}
	return nil
}
