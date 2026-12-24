package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
)

// The manifest, project.json. It holds no path of any machine.
type manifest struct {
	Forma   string `json:"forma"`
	Version int    `json:"version"` // of the format
	ID      string `json:"id"`
	Name    string `json:"name"`
	// The project's own version. A manifest may have none.
	ProjectVersion *Semver              `json:"project_version,omitempty"`
	Repositories   []manifestRepository `json:"repositories"`
}

type manifestRepository struct {
	Name   string `json:"name"`
	Remote string `json:"remote,omitempty"`
}

// repositories.json: where this machine has the repositories.
type bindings struct {
	Forma        string    `json:"forma"`
	Version      int       `json:"version"`
	Repositories []binding `json:"repositories"`
}

type binding struct {
	Project string `json:"project"`
	Name    string `json:"name"`
	Path    string `json:"path"`
}

const (
	manifestForma = "project"
	bindingsForma = "repositories"
	version       = 1
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// ErrBadName is a name that cannot name a project or a repository.
var ErrBadName = errors.New("a name is letters, digits, dots, dashes and underscores, and does not start with a dot or a dash")

func checkName(what, name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%q is not a %s name: %w", name, what, ErrBadName)
	}
	return nil
}

// readStrict reads a JSON file into into. The file's object and each object
// of its "repositories" list may hold only the keys given: encoding/json alone
// would take a key in another case.
func readStrict(src []byte, into any, keys, itemKeys []string) error {
	var value map[string]any
	if err := arch.DecodeJSON(src, &value); err != nil {
		return err
	}
	if err := onlyKeys(value, keys); err != nil {
		return err
	}
	list, ok := value["repositories"].([]any)
	if !ok {
		return fmt.Errorf(`"repositories" must be a list`)
	}
	for _, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("a repository must be an object")
		}
		if err := onlyKeys(object, itemKeys); err != nil {
			return err
		}
	}
	return json.Unmarshal(src, into)
}

func onlyKeys(object map[string]any, keys []string) error {
	for key, v := range object {
		if !slices.Contains(keys, key) {
			return fmt.Errorf("unknown key %q", key)
		}
		if v == nil {
			return fmt.Errorf("the key %q is null", key)
		}
	}
	return nil
}

func readManifest(dir string) (manifest, error) {
	file := filepath.Join(dir, ManifestFile)
	var m manifest
	src, err := os.ReadFile(file)
	if err != nil {
		return m, fmt.Errorf("read %s: %w", file, err)
	}
	err = readStrict(src, &m,
		[]string{"forma", "version", "id", "name", "project_version", "repositories"}, []string{"name", "remote"})
	if err == nil {
		err = m.check()
	}
	if err != nil {
		return m, fmt.Errorf("%s: %w", file, err)
	}
	return m, nil
}

func (m manifest) check() error {
	if m.Forma != manifestForma || m.Version != version {
		return fmt.Errorf(`not a project manifest of version %d: "forma" must be %q and "version" %d`, version, manifestForma, version)
	}
	if !arch.IsProjectID(m.ID) {
		return fmt.Errorf("%q is not a project ID", m.ID)
	}
	if err := checkName("project", m.Name); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range m.Repositories {
		if err := checkName("repository", r.Name); err != nil {
			return err
		}
		if seen[r.Name] {
			return fmt.Errorf("two repositories are named %q", r.Name)
		}
		seen[r.Name] = true
	}
	return nil
}

// readBindings reads repositories.json. A missing file holds no paths.
func (h Home) readBindings() (bindings, error) {
	file := h.repositories()
	b := bindings{Forma: bindingsForma, Version: version, Repositories: []binding{}}
	src, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return b, fmt.Errorf("read %s: %w", file, err)
	}
	err = readStrict(src, &b,
		[]string{"forma", "version", "repositories"}, []string{"project", "name", "path"})
	if err == nil {
		err = b.check()
	}
	if err != nil {
		return b, fmt.Errorf("%s: %w", file, err)
	}
	return b, nil
}

func (b bindings) check() error {
	if b.Forma != bindingsForma || b.Version != version {
		return fmt.Errorf(`not a repositories file of version %d: "forma" must be %q and "version" %d`, version, bindingsForma, version)
	}
	seen := map[[2]string]bool{}
	for _, r := range b.Repositories {
		if !arch.IsProjectID(r.Project) {
			return fmt.Errorf("%q is not a project ID", r.Project)
		}
		if err := checkName("repository", r.Name); err != nil {
			return err
		}
		if !filepath.IsAbs(r.Path) {
			return fmt.Errorf("the path %q is not absolute", r.Path)
		}
		key := [2]string{r.Project, r.Name}
		if seen[key] {
			return fmt.Errorf("two paths for the repository %q of %s", r.Name, r.Project)
		}
		seen[key] = true
	}
	return nil
}

// path is the recorded path of a repository, or "".
func (b bindings) path(project, name string) string {
	for _, r := range b.Repositories {
		if r.Project == project && r.Name == name {
			return r.Path
		}
	}
	return ""
}

// set records the path of a repository.
func (b *bindings) set(project, name, path string) {
	for i, r := range b.Repositories {
		if r.Project == project && r.Name == name {
			b.Repositories[i].Path = path
			return
		}
	}
	b.Repositories = append(b.Repositories, binding{project, name, path})
}

func (h Home) writeBindings(b bindings) error {
	return writeJSON(h.repositories(), b)
}

func writeJSON(file string, value any) error {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	return atomicfile.Write(file, out.Bytes())
}
