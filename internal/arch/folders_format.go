package arch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/diag"
)

// A Minted is a node folder that had no ID and was given one.
type Minted struct {
	ID  string
	Dir string // the folder, named by the ID once the formatter has run
	Old string // the folder it was before
}

// FormatFolders gives each node folder whose manifest has no ID a freshly
// minted one and names the folder by it. It changes nothing else: the ID is
// written as one more key of the manifest and every other byte stays, and
// a folder whose manifest has an ID is left alone, however it is named.
// With check set it writes and renames nothing and only returns what it
// would give. A manifest that is not JSON, or has no known kind, cannot be
// given an ID and is reported as a problem; so is a folder whose ID would
// name a folder that exists. Names that start with a dot are not looked at.
// The error is for a folder or file that cannot be read or written.
func FormatFolders(graphDir string, check bool) ([]Minted, []diag.Problem, error) {
	entries, err := os.ReadDir(graphDir)
	if err != nil {
		return nil, nil, fmt.Errorf("list %s: %w", graphDir, err)
	}
	var (
		out      []Minted
		problems []diag.Problem
	)
	for _, e := range entries {
		if !e.IsDir() || isHidden(e.Name()) {
			continue
		}
		dir := filepath.Join(graphDir, e.Name())
		file := filepath.Join(dir, NodeManifestFile)
		raw, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			continue // lint reports a folder with no manifest
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read %s: %w", file, err)
		}
		var value any
		if err := decodeJSON(raw, &value); err != nil {
			problems = append(problems, syntaxProblem(file, raw, err))
			continue
		}
		fields, _ := value.(map[string]any)
		if _, has := fields["id"]; fields == nil || has {
			continue
		}
		kind, _ := fields["kind"].(string)
		id, ok := Mint(kind)
		if !ok {
			problems = append(problems, folderErr(file, "kind", "the node has no ID and no kind to mint one for (the kinds are %s)", joinKinds()))
			continue
		}
		next, ok := insertID(raw, id)
		if !ok {
			problems = append(problems, folderErr(file, "id", "the manifest has no key to put an ID before"))
			continue
		}
		to := filepath.Join(graphDir, id)
		if _, err := os.Lstat(to); err == nil {
			problems = append(problems, folderErr(file, "id", "the folder %q exists", id))
			continue
		}
		m := Minted{ID: id, Dir: to, Old: dir}
		out = append(out, m)
		if check {
			continue
		}
		if err := atomicfile.Write(file, next); err != nil {
			return nil, nil, err
		}
		if err := os.Rename(dir, to); err != nil {
			return nil, nil, fmt.Errorf("name %s by its ID: %w", dir, err)
		}
	}
	SortProblems(problems)
	return out, problems, nil
}

func joinKinds() string {
	var b bytes.Buffer
	for i, k := range Kinds() {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(k)
	}
	return b.String()
}

// insertID writes an "id" key into the JSON object raw, after "version" when
// there is one and before the first key when there is not, with the
// separator the first key has before it. The rest of raw is kept byte for
// byte. It returns false for an object with no key.
func insertID(raw []byte, id string) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	open := int(dec.InputOffset())
	first := open
	for first < len(raw) && isJSONSpace(raw[first]) {
		first++
	}
	if first >= len(raw) || raw[first] != '"' {
		return nil, false
	}
	sep := raw[open:first]
	at := -1
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, false
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, false
		}
		if key == "version" {
			at = int(dec.InputOffset())
			break
		}
	}
	member := fmt.Sprintf(`"id": %q`, id)
	var out []byte
	if at >= 0 {
		out = append(out, raw[:at]...)
		out = append(out, ',')
		out = append(out, sep...)
		out = append(out, member...)
		out = append(out, raw[at:]...)
	} else {
		out = append(out, raw[:open]...)
		out = append(out, sep...)
		out = append(out, member...)
		out = append(out, ',')
		out = append(out, raw[open:]...)
	}
	return out, true
}

func isJSONSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }
