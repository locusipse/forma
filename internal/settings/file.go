package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A file is a settings file held as its lines, so that writing one value
// leaves every comment, key and table that was not written as it was.
type file struct {
	lines []string
	// headers are the lines that open a table, in order.
	headers []header
	entries map[string]entry
	twice   []string // names written more than once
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

var (
	headerLine = regexp.MustCompile(`^\s*\[\[?([^\[\]=,]+)\]\]?\s*(?:#.*)?$`)
	keyLine    = regexp.MustCompile(`^\s*([A-Za-z0-9_."-]+)\s*=[ \t]*`)
)

// load reads the settings file, a subset of TOML: tables, keys, strings and
// bare values, and comments. A file that is not there holds nothing.
func load(path string) (*file, error) {
	f := &file{entries: map[string]entry{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	f.lines = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	table := ""
	for i, line := range f.lines {
		if m := headerLine.FindStringSubmatch(line); m != nil {
			table = strings.TrimSpace(m[1])
			f.headers = append(f.headers, header{i, table})
			continue
		}
		m := keyLine.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		name := line[m[2]:m[3]]
		if table != "" {
			name = table + "." + name
		}
		value, length, err := read(line[m[1]:])
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, i+1, err)
		}
		if _, there := f.entries[name]; there {
			f.twice = append(f.twice, name)
		}
		f.entries[name] = entry{i, m[1], m[1] + length, value}
	}
	return f, nil
}

// read reads the value at the start of rest, and says how many bytes it is.
func read(rest string) (string, int, error) {
	switch {
	case strings.HasPrefix(rest, `"""`), strings.HasPrefix(rest, "'''"):
		return "", 0, errors.New("a multi-line string is not read")
	case strings.HasPrefix(rest, `"`):
		quoted, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return "", 0, errors.New("a string that does not end")
		}
		value, err := strconv.Unquote(quoted)
		return value, len(quoted), err
	case strings.HasPrefix(rest, "'"):
		value, _, ok := strings.Cut(rest[1:], "'")
		if !ok {
			return "", 0, errors.New("a string that does not end")
		}
		return value, len(value) + 2, nil
	}
	value, _, _ := strings.Cut(rest, "#")
	value = strings.TrimRight(value, " \t\r")
	return value, len(value), nil
}

// set puts the written form of a value under name.
func (f *file) set(name, written string) {
	if e, there := f.entries[name]; there {
		line := f.lines[e.line]
		f.lines[e.line] = line[:e.start] + written + line[e.end:]
		return
	}
	table, key := "", name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		table, key = name[:i], name[i+1:]
	}
	at := slices.IndexFunc(f.headers, func(h header) bool { return h.table == table })
	// A table that dotted keys at the top made is added to the same way.
	root := len(f.lines)
	if len(f.headers) > 0 {
		root = f.headers[0].line
	}
	for other, e := range f.entries {
		if table != "" && at < 0 && e.line < root && strings.HasPrefix(other, table+".") {
			table, key = "", name
		}
	}
	if table != "" && at < 0 {
		if len(f.lines) > 0 {
			f.lines = append(f.lines, "")
		}
		f.lines = append(f.lines, "["+table+"]", key+" = "+written)
		return
	}
	first, end := 0, root
	if table != "" {
		first, end = f.headers[at].line+1, len(f.lines)
		if at+1 < len(f.headers) {
			end = f.headers[at+1].line
		}
	}
	// Blank lines and comments at the end belong to what follows.
	for end > first {
		if t := strings.TrimSpace(f.lines[end-1]); t != "" && !strings.HasPrefix(t, "#") {
			break
		}
		end--
	}
	f.lines = slices.Insert(f.lines, end, key+" = "+written)
}

func (f *file) bytes() []byte { return []byte(strings.Join(f.lines, "\n") + "\n") }
