package arch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/schema"
)

// A node is a folder named by its ID that holds node.json, the manifest, and
// the files the manifest lists. A pattern is a folder named by the pattern
// that holds pattern.json and its listed files. The readers here load such
// folders with the standard library alone and report what breaks the schema
// or the file rules; they do not look across nodes.

// File names of the manifests.
const (
	NodeManifestFile    = "node.json"
	PatternManifestFile = "pattern.json"
)

// FileTypes is the closed list of types a manifest gives its files. The last two
// are for a proposal alone, which holds a change and its report.
var FileTypes = []string{"prose", "example", "exact-text", "verdict", "diagram", "migration", changeType, reportType}

// A Manifest is the content of a node.json.
type Manifest struct {
	Diagrams

	Forma   string `json:"forma"`
	Version int    `json:"version"`

	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Parent string `json:"parent"`
	Status string `json:"status"`

	Intent     string        `json:"intent"`
	From       string        `json:"from"`
	Pattern    *PatternRef   `json:"pattern"`
	Requires   []Requirement `json:"requires"`
	Exposes    []Exposure    `json:"exposes"`
	Owns       []string      `json:"owns"`
	Invariants []string      `json:"invariants"`
	Accept     []Acceptance  `json:"accept"`
	Entities   []EntityDecl  `json:"entities"`
	Audience   string        `json:"audience"`
	Class      string        `json:"class"`
	State      string        `json:"state"`
	Flagged    bool          `json:"flagged"`

	About        []string `json:"about"`
	Supersedes   string   `json:"supersedes"`
	SupersededBy string   `json:"supersededBy"`
	Cites        []Cite   `json:"cites"`
	Options      []string `json:"options"`
	Recommend    string   `json:"recommend"`
	Answer       string   `json:"answer"`
	Undo         string   `json:"undo"`
	SHA256       string   `json:"sha256"`
	Notes        string   `json:"notes"`
	Unplaced     []Span   `json:"unplaced"`

	Files []ManifestFile `json:"files"`

	// Dir is the folder the manifest was read from.
	Dir string `json:"-"`
}

// PatternRef is the pattern a node follows, with its version.
type PatternRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// A Requirement is a node this one may use, and what it uses of it. A link is
// the second form: it has no node and no uses, and names another project and
// one item that project exposes, both by ID.
type Requirement struct {
	Node string `json:"node"`
	Uses []Use  `json:"uses"`

	Project string   `json:"project"`
	Item    string   `json:"item"`
	Follow  string   `json:"follow"` // FollowLatest or FollowPinned
	Checked *Checked `json:"checked"`
}

// How a link follows the item it names.
const (
	FollowLatest = "latest"
	FollowPinned = "pinned"
)

// Checked is what a link was last checked against: the commit of the other
// project's folder, and its version then, "" while it had none.
type Checked struct {
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit"`
}

// IsLink reports whether the requirement reaches into another project.
func (r Requirement) IsLink() bool { return r.Project != "" }

// A Use is one exposed term a requirement uses.
type Use struct {
	Name   string `json:"name"`
	Access string `json:"access"`
}

// An Exposure is what a node shows to others under one or more terms, with
// the contract the terms share: at most one promise and one budget.
type Exposure struct {
	ID      string   `json:"id"` // "" unless one was minted
	Names   []string `json:"names"`
	Promise string   `json:"promise"`
	Budget  *Budget  `json:"budget"`
	Takes   []string `json:"takes"`
	Gives   string   `json:"gives"`
	Fails   []string `json:"fails"`
}

// A Budget bounds what an exposed term may cost: what is measured and,
// optionally, the limit it stays under.
type Budget struct {
	Measure string `json:"measure"`
	Under   string `json:"under,omitempty"`
}

// An Acceptance is a line that proves a feature's behaviour.
type Acceptance struct {
	Name  string   `json:"name"`
	Given []string `json:"given"`
	When  []string `json:"when"`
	Then  []string `json:"then"`
}

// An EntityDecl is an entity of a data model.
type EntityDecl struct {
	Name      string        `json:"name"`
	Fields    []EntityField `json:"fields"`
	BelongsTo []string      `json:"belongsTo"`
}

// An EntityField is one field of an entity.
type EntityField struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Unique bool   `json:"unique"`
}

// A Cite names a record a record cites.
type Cite struct {
	Ref        string `json:"ref"`
	Superseded bool   `json:"superseded"`
}

// A ManifestFile is a file of the folder, with its type.
type ManifestFile struct {
	Path string `json:"path"`
	Type string `json:"type"`
}

// A PatternManifest is the content of a pattern.json.
type PatternManifest struct {
	Forma          string         `json:"forma"`
	Version        int            `json:"version"`
	Name           string         `json:"name"`
	PatternVersion string         `json:"patternVersion"`
	Kind           string         `json:"kind"`
	Skeleton       string         `json:"skeleton"`
	Rules          []string       `json:"rules"`
	Class          string         `json:"class"`
	Flagged        bool           `json:"flagged"`
	From           string         `json:"from"`
	Purpose        string         `json:"purpose"`
	Good           string         `json:"good"`
	Bad            string         `json:"bad"`
	Files          []ManifestFile `json:"files"`

	// Dir is the folder the manifest was read from.
	Dir string `json:"-"`
}

var (
	nodeSchema    = sync.OnceValues(func() (*jsonSchema, error) { return compileSchema(schema.Node) })
	patternSchema = sync.OnceValues(func() (*jsonSchema, error) { return compileSchema(schema.Pattern) })
)

// ReadNodeFolders reads every folder of a graph folder: each holds a
// node.json that must follow the node schema, and files the manifest lists.
// Files in the graph folder itself are not nodes and are left alone, and so
// is every name that starts with a dot, in the graph folder and in a node's
// folder: a program that tidies a folder leaves such files there. The
// manifests that follow the schema are returned, sorted by folder name; the
// problems are sorted by file, line and column. A problem in a field is
// reported at the start of its manifest with the field's path in the
// message, because the standard library gives no position inside a value.
// The error is for a folder or file that cannot be read.
func ReadNodeFolders(graphDir string) ([]*Manifest, []diag.Problem, error) {
	entries, err := os.ReadDir(graphDir)
	if err != nil {
		return nil, nil, fmt.Errorf("list %s: %w", graphDir, err)
	}
	sch, err := nodeSchema()
	if err != nil {
		return nil, nil, err
	}
	var (
		out      []*Manifest
		problems []diag.Problem
	)
	for _, e := range entries {
		if !e.IsDir() || isHidden(e.Name()) {
			continue
		}
		dir := filepath.Join(graphDir, e.Name())
		doc, ps, err := readFolder(dir, NodeManifestFile, sch)
		if err != nil {
			return nil, nil, err
		}
		problems = append(problems, ps...)
		if doc == nil {
			continue
		}
		file := filepath.Join(dir, NodeManifestFile)
		misnamed := false
		if id, ok := doc.fields["id"].(string); ok && id != e.Name() {
			misnamed = true
			problems = append(problems, folderErr(file, "id", "the folder is named %q and the ID is %q: a node's folder is named by its ID", e.Name(), id))
		}
		if doc.fields["kind"] == "product" && doc.fields["status"] == "parked" {
			problems = append(problems, fileErr(file, "status", "parked-product", "the product node may not be parked: it is the root of the graph"))
		}
		if misnamed || len(ps) > 0 || len(doc.schemaErrs) > 0 {
			continue
		}
		var m Manifest
		if err := json.Unmarshal(doc.raw, &m); err != nil {
			return nil, nil, fmt.Errorf("read %s: %w", file, err)
		}
		m.Dir = dir
		out = append(out, &m)
	}
	SortProblems(problems)
	return out, problems, nil
}

// ReadPatternFolder reads one pattern folder: its pattern.json against the
// pattern schema, then the file rules. The purpose, good and bad keys must
// each name a file the manifest lists, as prose, example and example. The
// manifest is nil when the folder breaks the schema.
func ReadPatternFolder(dir string) (*PatternManifest, []diag.Problem, error) {
	sch, err := patternSchema()
	if err != nil {
		return nil, nil, err
	}
	doc, problems, err := readFolder(dir, PatternManifestFile, sch)
	if err != nil {
		return nil, nil, err
	}
	if doc == nil {
		return nil, problems, nil
	}
	file := filepath.Join(dir, PatternManifestFile)
	if name, ok := doc.fields["name"].(string); ok && name != filepath.Base(dir) {
		problems = append(problems, folderErr(file, "name", "the folder is %q and the pattern is %q: a pattern's folder is named by the pattern", filepath.Base(dir), name))
	}
	if len(doc.schemaErrs) > 0 {
		SortProblems(problems)
		return nil, problems, nil
	}
	var m PatternManifest
	if err := json.Unmarshal(doc.raw, &m); err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", file, err)
	}
	m.Dir = dir
	typeOf := map[string]string{}
	for _, f := range m.Files {
		typeOf[path.Clean(f.Path)] = f.Type
	}
	for _, role := range []struct{ key, path, want string }{
		{"purpose", m.Purpose, "prose"}, {"good", m.Good, "example"}, {"bad", m.Bad, "example"},
	} {
		got, listed := typeOf[path.Clean(role.path)]
		switch {
		case !listed:
			problems = append(problems, folderErr(file, role.key, "%q is not in files: the %s must be a listed file", role.path, role.key))
		case got != role.want:
			problems = append(problems, folderErr(file, role.key, "%q is listed as %q: the %s is a file of type %q", role.path, got, role.key, role.want))
		}
	}
	SortProblems(problems)
	return &m, problems, nil
}

// A folderDoc is a manifest that was read and decoded to JSON values.
type folderDoc struct {
	raw        []byte
	fields     map[string]any
	schemaErrs []schemaError
}

// readFolder reads the manifest of a folder, checks it against the schema
// and runs the file rules. It returns a nil document when the manifest is
// missing or is not JSON.
func readFolder(dir, manifest string, sch *jsonSchema) (*folderDoc, []diag.Problem, error) {
	file := filepath.Join(dir, manifest)
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, []diag.Problem{folderErr(file, "", "the folder has no %s", manifest)}, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", file, err)
	}
	var value any
	if err := decodeJSON(raw, &value); err != nil {
		return nil, []diag.Problem{syntaxProblem(file, raw, err)}, nil
	}
	var problems []diag.Problem
	doc := &folderDoc{raw: raw, schemaErrs: sch.validate(value)}
	doc.fields, _ = value.(map[string]any)
	for _, se := range doc.schemaErrs {
		problems = append(problems, schemaProblem(file, se))
	}
	problems = append(problems, lintFiles(dir, manifest, doc.fields)...)
	return doc, problems, nil
}

var fileTypePath = regexp.MustCompile(`^files\[\d+\]\.type$`)

// schemaProblem turns a schema error into a problem. A type outside the
// closed list of file types has a code of its own.
func schemaProblem(file string, se schemaError) diag.Problem {
	code := "schema"
	if fileTypePath.MatchString(se.Path) && strings.HasPrefix(se.Msg, "must be one of") {
		code = "unknown-file-type"
		se.Msg += " (a file's type is one of the closed list)"
	}
	return diag.Problem{Loc: diag.Loc{File: file, Line: 1, Col: 1}, Severity: diag.Error, Code: code, Msg: fieldMsg(se.Path, se.Msg)}
}

func folderErr(file, field, format string, args ...any) diag.Problem {
	return diag.Problem{Loc: diag.Loc{File: file, Line: 1, Col: 1}, Severity: diag.Error, Code: "folder", Msg: fieldMsg(field, fmt.Sprintf(format, args...))}
}

func fileErr(file, field, code, format string, args ...any) diag.Problem {
	return diag.Problem{Loc: diag.Loc{File: file, Line: 1, Col: 1}, Severity: diag.Error, Code: code, Msg: fieldMsg(field, fmt.Sprintf(format, args...))}
}

func fieldMsg(field, msg string) string {
	if field == "" {
		return msg
	}
	return field + ": " + msg
}

// syntaxProblem places a JSON syntax error at its line and column.
func syntaxProblem(file string, raw []byte, err error) diag.Problem {
	line, col := 1, 1
	code := "syntax"
	var se *json.SyntaxError
	var de *duplicateKeyError
	switch {
	case errors.As(err, &se):
		line, col = lineCol(raw, se.Offset)
	case errors.As(err, &de):
		line, col = lineCol(raw, de.Offset-int64(len(de.Key))-1)
		code = "duplicate-key"
	}
	return diag.Problem{Loc: diag.Loc{File: file, Line: line, Col: col}, Severity: diag.Error, Code: code, Msg: err.Error()}
}

// lineCol turns a byte offset (the count of bytes read when the error was
// found) into a line and column, both from 1.
func lineCol(raw []byte, offset int64) (int, int) {
	if offset > int64(len(raw)) {
		offset = int64(len(raw))
	}
	line, col := 1, 1
	for _, b := range raw[:max(offset-1, 0)] {
		if b == '\n' {
			line++
			col = 1
		} else if b&0xC0 != 0x80 {
			col++
		}
	}
	return line, col
}

// lintFiles checks a folder against the files its manifest lists: a listed
// file must be a path inside the folder that exists, and a file of the
// folder the manifest does not list is an error. The types are the schema's.
func lintFiles(dir, manifest string, fields map[string]any) []diag.Problem {
	file := filepath.Join(dir, manifest)
	var problems []diag.Problem
	listed := map[string]bool{}
	list, _ := fields["files"].([]any)
	for i, item := range list {
		entry, _ := item.(map[string]any)
		p, ok := entry["path"].(string)
		if !ok || p == "" {
			continue // the schema reports it
		}
		field := fmt.Sprintf("files[%d].path", i)
		clean := path.Clean(p)
		switch {
		case path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(p, `\`):
			problems = append(problems, fileErr(file, field, "file-outside", "%q must be a path inside the node's folder", p))
			continue
		case clean == manifest || clean == ".":
			problems = append(problems, fileErr(file, field, "file-outside", "%q is the manifest or the folder: list the other files only", p))
			continue
		case listed[clean]:
			problems = append(problems, fileErr(file, field, "duplicate-file", "%q is listed twice", p))
			continue
		}
		listed[clean] = true
		info, link, err := statInside(dir, clean)
		switch {
		case link:
			problems = append(problems, fileErr(file, field, "file-outside", "%q goes through a symbolic link: list a file of the folder, not a link", p))
		case err != nil:
			problems = append(problems, fileErr(file, field, "missing-file", "the listed file %q does not exist in the folder", p))
		case !info.Mode().IsRegular():
			problems = append(problems, fileErr(file, field, "missing-file", "the listed file %q is not a file", p))
		}
	}
	var present []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != dir && isHidden(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		present = append(present, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(present)
	for _, rel := range present {
		if rel != manifest && !listed[rel] {
			problems = append(problems, fileErr(filepath.Join(dir, filepath.FromSlash(rel)), "", "unlisted-file",
				"the file %q is in the folder but %s does not list it", rel, manifest))
		}
	}
	return problems
}

// isHidden reports whether a file or folder name starts with a dot. The
// program ignores such names: it neither lints nor hashes them.
func isHidden(name string) bool { return strings.HasPrefix(name, ".") }

// statInside describes the file at a clean slash path under dir without
// following symbolic links. It reports link when the file or a folder on its
// way is one, because a link may lead out of the node's folder.
func statInside(dir, clean string) (info fs.FileInfo, link bool, err error) {
	cur := dir
	for _, part := range strings.Split(clean, "/") {
		cur = filepath.Join(cur, part)
		info, err = os.Lstat(cur)
		if err != nil {
			return nil, false, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return info, true, nil
		}
	}
	return info, false, nil
}
