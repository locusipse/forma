package folder

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/project"
)

// maxName bounds a name that a repository or a project gave, where it is shown.
const maxName = 200

// plain reports whether a name can be shown as it is.
func plain(name string) bool { return line(name, maxName) == name }

// quoted is a name in quotes on one line.
func quoted(name string) string { return strconv.Quote(line(name, maxName)) }

// line makes text one line of at most max bytes, so that it cannot pose as
// other lines of what a person or a model is shown.
func line(text string, max int) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if len(text) <= max {
		return text
	}
	for max > 0 && !utf8.RuneStart(text[max]) {
		max--
	}
	return text[:max] + " [cut]"
}

// digest names a value by its content.
func digest(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // only plain values are given
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// gitRead runs a git command that only reads, in a repository that may
// configure anything: no program it names is started, nothing is fetched and no
// index is refreshed.
func gitRead(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	return project.ReadGit(ctx, dir, stdin, args...)
}
