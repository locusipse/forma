package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

// A file is a settings file held as its lines, so that writing one value
// leaves every comment, key and table that was not written as it was.
type file struct {
	path  string
	lines []string
	// headers are the lines that open a table, in order.
	headers []header
	entries map[string]entry
	tables  map[string]int // how each table was made
}

type header struct {
	line  int
	table string
}

// An entry is where a value is: the bytes from start to end of a line.
type entry struct {
	line, start, end int
	value            string
}

// How a table was made: named on the way to another, by a dotted key, or by a
// line of its own.
const (
	implicit = iota + 1
	dotted
	named
)

const (
	keys   = `[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*`
	digits = `[0-9](?:_?[0-9])*`
	number = `[+-]?(?:0|[1-9](?:_?[0-9])*)(?:\.` + digits + `)?(?:[eE][+-]?` + digits + `)?`
)

var (
	headerLine  = regexp.MustCompile(`^[ \t]*\[[ \t]*(` + keys + `)[ \t]*\][ \t]*(?:#.*)?$`)
	keyLine     = regexp.MustCompile(`^[ \t]*(` + keys + `)[ \t]*=[ \t]*`)
	blankLine   = regexp.MustCompile(`^[ \t]*(?:#.*)?$`)
	bareValue   = regexp.MustCompile(`^(?:true|false|` + number + `)`)
	wholeNumber = regexp.MustCompile(`^` + number + `$`)
	basicString = regexp.MustCompile(`^"(?:[^"\\]|\\(?:[btnfr"\\]|u[0-9A-Fa-f]{4}|U[0-9A-Fa-f]{8}))*"`)
)

// load reads the settings file. A file that is not there holds nothing.
func load(path string) (*file, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var lines []string
	if len(data) > 0 {
		lines = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	return parse(path, lines)
}

// parse reads a strict subset of TOML, one line at a time: tables, keys,
// strings on one line, decimal numbers, true, false and comments. A line that
// is anything else is refused, never skipped.
func parse(path string, lines []string) (*file, error) {
	f := &file{path: path, lines: lines, entries: map[string]entry{}, tables: map[string]int{}}
	table := ""
	for i, line := range lines {
		refused := func(err error) (*file, error) { return nil, fmt.Errorf("%s:%d: %w", path, i+1, err) }
		line = strings.TrimSuffix(line, "\r")
		if !utf8.ValidString(line) || strings.ContainsFunc(line, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f }) {
			return refused(errors.New("a control character, or bytes that are not UTF-8"))
		}
		if blankLine.MatchString(line) {
			continue
		}
		if m := headerLine.FindStringSubmatch(line); m != nil {
			table = m[1]
			if err := f.define(table); err != nil {
				return refused(err)
			}
			f.headers = append(f.headers, header{i, table})
			continue
		}
		m := keyLine.FindStringSubmatchIndex(line)
		if m == nil {
			return refused(errors.New("this line is not a [table], a key = value or a comment"))
		}
		value, length, err := read(line[m[1]:])
		if err != nil {
			return refused(err)
		}
		if !blankLine.MatchString(line[m[1]+length:]) {
			return refused(errors.New("there is text after the value"))
		}
		name, err := f.key(table, line[m[2]:m[3]])
		if err != nil {
			return refused(err)
		}
		f.entries[name] = entry{i, m[1], m[1] + length, value}
	}
	return f, nil
}

// within records that the table name holds another one or a key.
func (f *file) within(name string, how int) error {
	if _, there := f.entries[name]; there {
		return fmt.Errorf("%s is a value and cannot be a table too", name)
	}
	if isSetting(name) {
		return fmt.Errorf("%s is a setting, not a table", name)
	}
	switch {
	case how == implicit && f.tables[name] == 0:
		f.tables[name] = implicit
	case how == dotted && (f.tables[name] == 0 || f.tables[name] == dotted):
		f.tables[name] = dotted
	case how == dotted:
		return fmt.Errorf("the table %s is made in another place", name)
	}
	return nil
}

// define records the line [table].
func (f *file) define(table string) error {
	parts := strings.Split(table, ".")
	for i := 1; i < len(parts); i++ {
		if err := f.within(strings.Join(parts[:i], "."), implicit); err != nil {
			return err
		}
	}
	if how := f.tables[table]; how == dotted || how == named {
		return fmt.Errorf("the table %s is made more than once", table)
	}
	if err := f.within(table, named); err != nil {
		return err
	}
	f.tables[table] = named
	return nil
}

// key records a key under table and returns its whole name.
func (f *file) key(table, key string) (string, error) {
	parts := strings.Split(key, ".")
	name := table
	for i, part := range parts {
		if name != "" {
			name += "."
		}
		name += part
		if i < len(parts)-1 {
			if err := f.within(name, dotted); err != nil {
				return "", err
			}
		}
	}
	if _, there := f.entries[name]; there {
		return "", fmt.Errorf("%s is written more than once", name)
	}
	if f.tables[name] != 0 {
		return "", fmt.Errorf("%s is a table and cannot be a value too", name)
	}
	return name, nil
}

func isSetting(name string) bool {
	_, err := find(name)
	return err == nil
}

// read reads the value at the start of rest, and says how many bytes it is.
func read(rest string) (string, int, error) {
	switch {
	case strings.HasPrefix(rest, `"""`), strings.HasPrefix(rest, "'''"):
		return "", 0, errors.New("a multi-line string is not read")
	case strings.HasPrefix(rest, `"`):
		quoted := basicString.FindString(rest)
		value, err := strconv.Unquote(quoted)
		if err != nil {
			return "", 0, errors.New("a string that does not end, or has an escape that TOML does not have")
		}
		return value, len(quoted), nil
	case strings.HasPrefix(rest, "'"):
		value, _, ok := strings.Cut(rest[1:], "'")
		if !ok {
			return "", 0, errors.New("a string that does not end")
		}
		return value, len(value) + 2, nil
	}
	value := bareValue.FindString(rest)
	if value == "" {
		return "", 0, errors.New("a value is a string in quotes, a decimal number, true or false")
	}
	return strings.ReplaceAll(value, "_", ""), len(value), nil
}

// set returns the file with the written form of a value under name. It refuses
// a result that could not be read back.
func (f *file) set(name, written string) ([]byte, error) {
	lines := slices.Clone(f.lines)
	if e, there := f.entries[name]; there {
		lines[e.line] = lines[e.line][:e.start] + written + lines[e.line][e.end:]
	} else {
		lines = f.add(lines, name, written)
	}
	return f.written(name, lines)
}

// line is the line that sets name, with a comment on it; "" when none does.
func (f *file) line(name string) string {
	e, there := f.entries[name]
	if !there {
		return ""
	}
	return strings.TrimSpace(f.lines[e.line])
}

// unset returns the file without the line of name. A file that does not set it
// comes back as it is.
func (f *file) unset(name string) ([]byte, error) {
	lines := slices.Clone(f.lines)
	if e, there := f.entries[name]; there {
		lines = slices.Delete(lines, e.line, e.line+1)
	}
	return f.written(name, lines)
}

// written is what the file holds with these lines. It refuses a result that
// could not be read back.
func (f *file) written(name string, lines []string) ([]byte, error) {
	if _, err := parse(f.path, lines); err != nil {
		return nil, fmt.Errorf("%s cannot be written into %s as it is, mend it by hand (%w)", name, f.path, err)
	}
	if len(lines) == 0 {
		return nil, nil
	}
	return []byte(strings.Join(lines, "\n") + "\n"), nil
}

// add puts a line for a key that the file does not have.
func (f *file) add(lines []string, name, written string) []string {
	table, key := "", name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		table, key = name[:i], name[i+1:]
	}
	at := slices.IndexFunc(f.headers, func(h header) bool { return h.table == table })
	// A table that dotted keys at the top made is added to the same way.
	root := len(lines)
	if len(f.headers) > 0 {
		root = f.headers[0].line
	}
	for other, e := range f.entries {
		if table != "" && at < 0 && e.line < root && strings.HasPrefix(other, table+".") {
			table, key = "", name
		}
	}
	if table != "" && at < 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		return append(lines, "["+table+"]", key+" = "+written)
	}
	first, end := 0, root
	if table != "" {
		first, end = f.headers[at].line+1, len(lines)
		if at+1 < len(f.headers) {
			end = f.headers[at+1].line
		}
	}
	// Blank lines and comments at the end belong to what follows.
	for end > first {
		if t := strings.TrimSpace(lines[end-1]); t != "" && !strings.HasPrefix(t, "#") {
			break
		}
		end--
	}
	return slices.Insert(lines, end, key+" = "+written)
}

// target is the file that path names: itself, or where its link leads. A link
// that leads nowhere is refused: a write would put a plain file in its place.
func target(path string) (string, error) {
	to, err := filepath.EvalSymlinks(path)
	if err == nil {
		return to, nil
	}
	if info, lerr := os.Lstat(path); lerr == nil && info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is a link that leads nowhere: mend it by hand", path)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return path, nil
	}
	return "", err
}

// lock holds the folder of path until the returned function is called, so that
// of two writes at once the second reads what the first wrote.
func lock(path string) (func(), error) {
	folder, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(folder.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		folder.Close()
		return nil, err
	}
	return func() { folder.Close() }, nil
}
