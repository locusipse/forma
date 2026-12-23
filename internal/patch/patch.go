// Package patch writes the difference between two sets of text files as git
// does, reads it back and applies it. It is strict where git is lenient: a
// patch names the whole hash of each file before and after, a file that is
// neither is refused, and nothing is searched for near the place a hunk names.
// It runs no other program.
package patch

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// None is the hash git writes for a file that is not there.
const None = "0000000000000000000000000000000000000000"

const (
	context = 3
	// maxCells bounds the table that finds the lines two texts share. Beyond it
	// the part that differs is written as removed and added whole.
	maxCells = 4 << 20
	noEOL    = `\ No newline at end of file`
)

// ErrMoved is a file that is neither what the patch was made from nor what it
// makes.
var ErrMoved = errors.New("it is not the file the change was made from")

// A File is what a patch does to one file. Before or After is None when the
// file is added or removed.
type File struct {
	Path          string // with slashes, relative to the folder the patch is of
	Before, After string // the hash git gives the bytes
	hunks         []hunk
}

type hunk struct {
	from, count int // the lines of the old file it covers, from 1
	lines       []line
}

type line struct {
	op   byte // ' ', '-' or '+'
	text string
}

// Sum is the hash git gives the content of a file.
func Sum(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// Diff writes what turns the files of before into those of after, by path, the
// paths in order. It is empty when they are the same. A file that is not text,
// or whose name a patch would have to quote, is an error.
func Diff(before, after map[string][]byte) ([]byte, error) {
	var paths []string
	for p := range before {
		paths = append(paths, p)
	}
	for p := range after {
		if _, both := before[p]; !both {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	var out bytes.Buffer
	for _, p := range paths {
		old, had := before[p]
		now, has := after[p]
		if had && has && bytes.Equal(old, now) {
			continue
		}
		if err := checkPath(p); err != nil {
			return nil, err
		}
		if !isText(old) || !isText(now) {
			return nil, fmt.Errorf("%s is not text", p)
		}
		from, to := "a/"+p, "b/"+p
		fmt.Fprintf(&out, "diff --git %s %s\n", from, to)
		sums := [2]string{None, None}
		switch {
		case !had:
			fmt.Fprintf(&out, "new file mode 100644\n")
			from, sums[1] = "/dev/null", Sum(now)
			fmt.Fprintf(&out, "index %s..%s\n", sums[0], sums[1])
		case !has:
			fmt.Fprintf(&out, "deleted file mode 100644\n")
			to, sums[0] = "/dev/null", Sum(old)
			fmt.Fprintf(&out, "index %s..%s\n", sums[0], sums[1])
		default:
			fmt.Fprintf(&out, "index %s..%s 100644\n", Sum(old), Sum(now))
		}
		if len(old) == 0 && len(now) == 0 {
			continue // an empty file is added or removed, with no line to show
		}
		fmt.Fprintf(&out, "--- %s\n+++ %s\n", label(from), label(to))
		writeHunks(&out, compare(split(old), split(now)))
	}
	return out.Bytes(), nil
}

// label is a name on the lines before the hunks: git ends one that holds a
// space with a tab, so that a date cannot be taken for a part of it.
func label(name string) string {
	if strings.Contains(name, " ") {
		return name + "\t"
	}
	return name
}

func isText(b []byte) bool { return utf8.Valid(b) && !bytes.ContainsRune(b, 0) }

func checkPath(p string) error {
	switch {
	case p == "" || p == "." || path.Clean(p) != p || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../"):
		return fmt.Errorf("%q is not a path inside the folder", p)
	case !utf8.ValidString(p) || strings.ContainsAny(p, "\"\\") || strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return fmt.Errorf("%q has a character that a change cannot name", p)
	}
	return nil
}

// split cuts a text after each line feed. The last line may have none.
func split(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(b), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// compare lists every line of the two texts once, in order: kept, removed or
// added.
func compare(a, b []string) []line {
	var head, tail []line
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		head = append(head, line{' ', a[0]})
		a, b = a[1:], b[1:]
	}
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	for _, s := range a[len(a)-n:] {
		tail = append(tail, line{' ', s})
	}
	a, b = a[:len(a)-n], b[:len(b)-n]
	out := head
	if len(a) > 0 && len(b) > 0 && len(a) <= maxCells/len(b) {
		// common[i][j] is how many lines a[i:] and b[j:] share, in order
		common := make([][]int32, len(a)+1)
		for i := range common {
			common[i] = make([]int32, len(b)+1)
		}
		for i := len(a) - 1; i >= 0; i-- {
			for j := len(b) - 1; j >= 0; j-- {
				if a[i] == b[j] {
					common[i][j] = common[i+1][j+1] + 1
				} else {
					common[i][j] = max(common[i+1][j], common[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(a) && j < len(b) {
			switch {
			case a[i] == b[j]:
				out = append(out, line{' ', a[i]})
				i, j = i+1, j+1
			case common[i+1][j] >= common[i][j+1]:
				out = append(out, line{'-', a[i]})
				i++
			default:
				out = append(out, line{'+', b[j]})
				j++
			}
		}
		a, b = a[i:], b[j:]
	}
	for _, s := range a {
		out = append(out, line{'-', s})
	}
	for _, s := range b {
		out = append(out, line{'+', s})
	}
	return append(out, tail...)
}

// writeHunks writes the changed lines with the lines around them. Changes with
// no more than twice that many lines between them share a hunk.
func writeHunks(out *bytes.Buffer, all []line) {
	oldAt, newAt := 1, 1 // the numbers of the line all[at]
	for at := 0; at < len(all); {
		first := at
		for first < len(all) && all[first].op == ' ' {
			first++
		}
		if first == len(all) {
			return
		}
		start := max(at, first-context)
		oldAt, newAt = oldAt+start-at, newAt+start-at
		end, kept := first, 0 // end is just after the last changed line
		for i := first; i < len(all) && kept <= 2*context; i++ {
			if all[i].op == ' ' {
				kept++
			} else {
				end, kept = i+1, 0
			}
		}
		end = min(len(all), end+context)
		var olds, news int
		for _, l := range all[start:end] {
			if l.op != '+' {
				olds++
			}
			if l.op != '-' {
				news++
			}
		}
		fmt.Fprintf(out, "@@ -%s +%s @@\n", span(oldAt, olds), span(newAt, news))
		for _, l := range all[start:end] {
			out.WriteByte(l.op)
			out.WriteString(l.text)
			if !strings.HasSuffix(l.text, "\n") {
				out.WriteString("\n" + noEOL + "\n")
			}
		}
		oldAt, newAt, at = oldAt+olds, newAt+news, end
	}
}

// span is a hunk's place in one of the files. With no line there it names the
// line before.
func span(at, count int) string {
	switch count {
	case 0:
		return fmt.Sprintf("%d,0", at-1)
	case 1:
		return strconv.Itoa(at)
	}
	return fmt.Sprintf("%d,%d", at, count)
}

var (
	indexLine = regexp.MustCompile(`^index ([0-9a-f]{40})\.\.([0-9a-f]{40})( 100644)?$`)
	hunkLine  = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
)

// Parse reads what Diff wrote. It takes only that form: whole hashes, no
// renames, no modes but that of a plain file, and nothing between the files.
func Parse(data []byte) ([]File, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("the change is not UTF-8")
	}
	lines := split(data)
	at := 0
	bad := func(format string, args ...any) error {
		return fmt.Errorf("line %d: %s", at+1, fmt.Sprintf(format, args...))
	}
	peek := func() string {
		if at < len(lines) {
			return strings.TrimSuffix(lines[at], "\n")
		}
		return ""
	}
	seen := map[string]bool{}
	var out []File
	for at < len(lines) {
		names, ok := strings.CutPrefix(peek(), "diff --git a/")
		half := (len(names) - len(" b/")) / 2
		if !ok || half < 1 || names != names[:half]+" b/"+names[:half] {
			return nil, bad("expected the line that names a file")
		}
		f := File{Path: names[:half]}
		if err := checkPath(f.Path); err != nil {
			return nil, bad("%v", err)
		}
		if seen[f.Path] {
			return nil, bad("%s is changed twice", f.Path)
		}
		seen[f.Path] = true
		at++
		from, to := "a/"+f.Path, "b/"+f.Path
		mode := peek()
		switch mode {
		case "new file mode 100644":
			from = "/dev/null"
			at++
		case "deleted file mode 100644":
			to = "/dev/null"
			at++
		}
		sums := indexLine.FindStringSubmatch(peek())
		if sums == nil {
			return nil, bad("expected the two hashes of %s", f.Path)
		}
		f.Before, f.After = sums[1], sums[2]
		if (f.Before == None) != (from == "/dev/null") || (f.After == None) != (to == "/dev/null") || f.Before == f.After {
			return nil, bad("the hashes of %s do not say what happens to it", f.Path)
		}
		at++
		if strings.HasPrefix(peek(), "--- ") {
			if peek() != "--- "+label(from) {
				return nil, bad("expected --- %s", from)
			}
			at++
			if peek() != "+++ "+label(to) {
				return nil, bad("expected +++ %s", to)
			}
			at++
			for strings.HasPrefix(peek(), "@@ ") {
				m := hunkLine.FindStringSubmatch(peek())
				if m == nil {
					return nil, bad("not a place in a file")
				}
				number := func(s string) int {
					if s == "" {
						return 1
					}
					n, err := strconv.Atoi(s)
					if err != nil {
						return -1
					}
					return n
				}
				h := hunk{from: number(m[1]), count: number(m[2])}
				olds, news := h.count, number(m[4])
				if h.from < 0 || olds < 0 || news < 0 {
					return nil, bad("not a place in a file")
				}
				if olds == 0 {
					h.from++
				}
				at++
				for olds > 0 || news > 0 {
					if at >= len(lines) {
						return nil, bad("the change ends inside a file")
					}
					l := line{lines[at][0], lines[at][1:]}
					switch {
					case l.op == ' ' && olds > 0 && news > 0:
						olds, news = olds-1, news-1
					case l.op == '-' && olds > 0:
						olds--
					case l.op == '+' && news > 0:
						news--
					default:
						return nil, bad("expected a line that is kept, removed or added")
					}
					at++
					if peek() == noEOL {
						l.text = strings.TrimSuffix(l.text, "\n")
						at++
					}
					h.lines = append(h.lines, l)
				}
				f.hunks = append(f.hunks, h)
			}
			if len(f.hunks) == 0 {
				return nil, bad("expected what changes in %s", f.Path)
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// Apply gives the file after the change, and whether it is to be there. now is
// the file as it is, and has says that it is there. A file that is already as
// the change leaves it is given back, so a change that was cut off can be
// applied again. Any other file than the one the change was made from is
// ErrMoved.
func (f File) Apply(now []byte, has bool) (after []byte, keep bool, err error) {
	sum := None
	if has {
		sum = Sum(now)
	}
	switch sum {
	case f.After:
		return now, has, nil
	case f.Before:
	default:
		return nil, false, fmt.Errorf("%s: %w", f.Path, ErrMoved)
	}
	old := split(now)
	var out strings.Builder
	at := 0
	for _, h := range f.hunks {
		if h.from-1 < at || h.from-1 > len(old) {
			return nil, false, fmt.Errorf("%s: the change names line %d, which is not there", f.Path, h.from)
		}
		for ; at < h.from-1; at++ {
			out.WriteString(old[at])
		}
		for _, l := range h.lines {
			if l.op != '+' {
				if at >= len(old) || old[at] != l.text {
					return nil, false, fmt.Errorf("%s: line %d is not what the change says", f.Path, at+1)
				}
				at++
			}
			if l.op != '-' {
				out.WriteString(l.text)
			}
		}
	}
	for ; at < len(old); at++ {
		out.WriteString(old[at])
	}
	after = []byte(out.String())
	if f.After == None {
		if len(after) > 0 {
			return nil, false, fmt.Errorf("%s: the change removes the file and leaves lines of it", f.Path)
		}
		return nil, false, nil
	}
	if Sum(after) != f.After {
		return nil, false, fmt.Errorf("%s: the change does not give the file it names", f.Path)
	}
	return after, true, nil
}
