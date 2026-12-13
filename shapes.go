// Package forma holds the files the forma program carries inside it: the
// projection of each spec shape. A shipped shape keeps its projection in
// its skill folder; a shape that is only projected, with no skill of its
// own, lives in shapes/.
package forma

import (
	"embed"
	"io/fs"
)

//go:embed plugins/forma/skills/*/projection shapes
var shapes embed.FS

// Shape returns the folder of a shipped shape's projection, and false if
// the shape has none.
func Shape(name string) (fs.FS, bool) {
	if name == "" || name == "." || name == ".." {
		return nil, false
	}
	for _, dir := range []string{"plugins/forma/skills/" + name + "/projection", "shapes/" + name} {
		sub, err := fs.Sub(shapes, dir)
		if err != nil {
			continue
		}
		if _, err := fs.Stat(sub, "shape.kdl"); err == nil {
			return sub, true
		}
	}
	return nil, false
}

// Shapes lists the shipped shapes that have a projection.
func Shapes() []string {
	var out []string
	for _, dir := range []string{"plugins/forma/skills", "shapes"} {
		entries, _ := fs.ReadDir(shapes, dir)
		for _, e := range entries {
			if _, ok := Shape(e.Name()); ok {
				out = append(out, e.Name())
			}
		}
	}
	return out
}
