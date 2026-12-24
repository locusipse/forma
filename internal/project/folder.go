package project

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/arch"
)

// IsFolder reports whether dir is a project folder: its project.json is a
// manifest of Forma's, or it has one and is a folder of Forma's home. A graph
// beside its code is none, and with no project.json the home is not read.
func IsFolder(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	// A code repository may have a project.json of another program.
	var mark struct {
		Forma any `json:"forma"`
	}
	src, err := os.ReadFile(filepath.Join(abs, ManifestFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err == nil && json.Unmarshal(src, &mark) == nil && mark.Forma == manifestForma {
		return true
	}
	h, err := DefaultHome()
	if err != nil {
		return false
	}
	folder, in := h.folderOf(realPath(abs))
	return in && sameFile(folder, abs)
}

// FolderAt returns the project whose folder dir is, with where this machine
// has its repositories. ok is false when dir is not a project folder. One
// whose manifest cannot be read is an error.
func FolderAt(dir string) (p Project, ok bool, err error) {
	if !IsFolder(dir) {
		return Project{}, false, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Project{}, false, err
	}
	m, err := readManifest(abs)
	if err != nil {
		return Project{}, false, err
	}
	h, err := DefaultHome()
	if err != nil {
		return Project{}, false, err
	}
	b, err := h.readBindings()
	if err != nil {
		return Project{}, false, err
	}
	return stored{abs, m}.view(b), true, nil
}

// A StateCache keeps what reading other projects found that their commits fix,
// so that a caller that asks again does not walk the history again. Its user
// serialises the calls. The zero value is empty.
type StateCache struct {
	states   map[string]State           // by folder and commit
	versions map[string]string          // the version, by folder and commit
	since    map[string][]VersionChange // by folder, checked commit, HEAD and item
	ancestor map[string]bool            // by folder, commit and HEAD
}

// keep stores a value in a map of the cache, making the map when needed.
func keep[V any](m *map[string]V, key string, value V) {
	if *m == nil {
		*m = map[string]V{}
	}
	(*m)[key] = value
}

// GraphLinks is the links of the graph of a project of this home, as Links
// reports them. It writes nothing.
func (h Home) GraphLinks(g *arch.Graph, cache *StateCache) []LinkStatus {
	s := h.sources()
	s.cache = cache
	return s.statuses(g)
}
