package settings

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func written(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// What the reader does not understand is refused with its file and line, never
// skipped or read as something else.
func TestTheReaderRefusesWhatItDoesNotUnderstand(t *testing.T) {
	name := all[0].name
	for text, line := range map[string]int{
		name + `: "off"`:                       1,
		`extract . depth = "parts"`:            1,
		name + ` = "off" junk`:                 1,
		name + " = off":                        1,
		"# c\nx = [\n[\"b\"]\n]":               2,
		"x = [1]":                              1,
		"x = { a = 1 }":                        1,
		"extract = { max_cost = 5 }":           1,
		"[\"extract\"]":                        1,
		"[[extract]]":                          1,
		"[extract]\n\"depth\" = 1":             2,
		"x = \"\"\"\n\"\"\"":                   1,
		"x = \"a":                              1,
		`x = "\q"`:                             1,
		"x = 05":                               1,
		"x = .5":                               1,
		"x = 2020-01-01":                       1,
		"x = 1\nx = 2":                         2,
		"[a]\n\n[a]":                           3,
		"a = 1\n[a]":                           2,
		"a = 1\na.b = 2":                       2,
		"a.b = 1\n[a]":                         2,
		"[a.b]\n[a]\nb.c = 1":                  3,
		"x = 1 # \x01":                         1,
		"x = \"\xff\"":                         1,
		"a = 1\rb = 2":                         1,
		"[" + name + "]":                       1,
		"[" + name + ".more]":                  1,
		name + ".more = 1":                     1,
		"# fine\n[other]\nx = 1\nnot a line\n": 4,
	} {
		path := written(t, text+"\n")
		_, err := load(path)
		if where := path + ":" + strconv.Itoa(line) + ":"; err == nil || !strings.Contains(err.Error(), where) {
			t.Errorf("%q: want an error at line %d, got %v", text, line, err)
		}
	}
}

func TestTheReaderReadsItsSubset(t *testing.T) {
	text := "# c\r\n\r\ntop = \"a\\t\\\"b\\u00e9\" # c\r\nlit = 'C:\\x#'\nn = -1_000.5e+2\nyes = true\n[ a.b ] # c\n  k= 0\n[a]\nz.y = false\n[a.z.w]\n"
	f, err := load(written(t, text))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"top": "a\t\"bé", "lit": `C:\x#`, "n": "-1000.5e+2", "yes": "true", "a.b.k": "0", "a.z.y": "false",
	} {
		if got := f.entries[name].value; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
