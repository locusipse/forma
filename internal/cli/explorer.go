//go:build explorer

package cli

import (
	"embed"
	"io/fs"
)

//go:embed explorer_dist/index.html explorer_dist/prototype.js
var assets embed.FS

func init() {
	packagedExplorer = mustExplorer()
}

func mustExplorer() fs.FS {
	viewer, err := fs.Sub(assets, "explorer_dist")
	if err != nil {
		panic(err)
	}
	return viewer
}
