package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/testutil"
)

// nodeByPath finds the node of a project with the dotted name, and fails the
// test when there is none.
func nodeByPath(t *testing.T, project, path string) *arch.Node {
	t.Helper()
	dir, err := arch.Dir(project)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		if n.Path == path {
			return n
		}
	}
	t.Fatalf("no node %q in %s", path, project)
	return nil
}

// addNode writes a node folder into the graph of a project and returns its
// ID. The parent is the dotted name of the node it is under, or "" for the
// product. props are the other keys of the manifest; a string value that
// starts with @ names a node by its dotted name and is replaced by its ID. A
// prose file, when text is not empty, is listed as text.md.
func addNode(t *testing.T, project, id, kind, name, parent string, props map[string]any, text string) string {
	t.Helper()
	dir, err := arch.Dir(project)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]string{}
	product := ""
	for _, n := range g.Nodes {
		byPath[n.Path] = n.ID
		if n.Kind == arch.ProductKind {
			product = n.ID
		}
	}
	var resolve func(v any) any
	resolve = func(v any) any {
		switch x := v.(type) {
		case string:
			if p, ok := strings.CutPrefix(x, "@"); ok {
				if id, ok := byPath[p]; ok {
					return id
				}
				t.Fatalf("no node %q to name in the manifest of %s", p, name)
			}
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = resolve(e)
			}
			return out
		case map[string]any:
			out := map[string]any{}
			for k, e := range x {
				out[k] = resolve(e)
			}
			return out
		}
		return v
	}
	m := map[string]any{"forma": "node", "version": 1, "id": id, "kind": kind, "name": name, "files": []any{}}
	if parent == "" {
		m["parent"] = product
	} else {
		m["parent"] = resolve("@" + parent)
	}
	for k, v := range props {
		m[k] = resolve(v)
	}
	folder := filepath.Join(dir, id)
	if text != "" {
		m["files"] = []any{map[string]any{"path": "text.md", "type": "prose"}}
		testutil.Write(t, folder, map[string]string{"text.md": text + "\n"})
	}
	writeManifest(t, filepath.Join(folder, arch.NodeManifestFile), m)
	return id
}

func writeManifest(t *testing.T, file string, m map[string]any) {
	t.Helper()
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// editNode rewrites the manifest of the node with the dotted name: change
// is called with the manifest as a generic object. A string value that
// starts with @ names a node and is replaced by its ID.
func editNode(t *testing.T, project, path string, change func(m map[string]any)) {
	t.Helper()
	n := nodeByPath(t, project, path)
	b, err := os.ReadFile(n.File())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	writeManifest(t, n.File(), m)
}

// idOf is the ID of the node with the dotted name.
func idOf(t *testing.T, project, path string) string {
	t.Helper()
	return nodeByPath(t, project, path).ID
}
