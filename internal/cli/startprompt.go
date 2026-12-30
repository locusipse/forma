package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxPromptSent is how large a prompt may be as intake sends it to a model: its
// lines as JSON, and that as a JSON string. Intake takes 150000 bytes of a drop
// and the graph in one turn; the rest is left for the graph and for the changes
// a person sends back.
const maxPromptSent = 100000

// errPromptSources is a prompt that is not given in one way.
var errPromptSources = errors.New("give one prompt")

// A promptSource is where the prompt of a new project can come from.
type promptSource struct {
	words []string // the word "-" alone is standard input
	file  string
	// stdin is read when "-" asks for it, or when nothing else is given and it
	// is no terminal.
	stdin    io.Reader
	terminal bool
}

// prompt is the text given, byte for byte. Words are joined by one space.
func (s promptSource) prompt() ([]byte, error) {
	dash := slices.Contains(s.words, "-")
	switch {
	case dash && (len(s.words) > 1 || s.file != ""):
		return nil, fmt.Errorf("%w: words, --file or standard input, not two; a word - alone means standard input: "+
			"quote the whole prompt to keep the - in it", errPromptSources)
	case s.file != "" && len(s.words) > 0:
		return nil, fmt.Errorf("%w: words, --file or standard input, not two", errPromptSources)
	}
	var text []byte
	var err error
	switch {
	case s.file != "":
		var f *os.File
		if f, err = os.Open(s.file); err == nil {
			defer f.Close()
			text, err = readPrompt(f)
		}
	case dash || len(s.words) == 0 && !s.terminal:
		text, err = readPrompt(s.stdin)
	case len(s.words) > 0:
		text = []byte(strings.Join(s.words, " "))
	default:
		return nil, fmt.Errorf("%w: as words, with --file, or on standard input", errPromptSources)
	}
	switch {
	case err != nil:
		return nil, fmt.Errorf("read the prompt: %w; nothing was made", err)
	case len(text) > maxPromptSent:
		return nil, promptTooLong()
	case !utf8.Valid(text):
		return nil, errors.New("the prompt is not UTF-8 text; nothing was made")
	case len(bytes.TrimSpace(text)) == 0:
		return nil, errors.New("the prompt is empty; nothing was made")
	case bytes.IndexByte(text, 0) >= 0:
		return nil, errors.New("the prompt holds a NUL byte; nothing was made")
	case sentSize(text) > maxPromptSent:
		return nil, promptTooLong()
	}
	return text, nil
}

// readPrompt reads no more than shows that a prompt is too long.
func readPrompt(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxPromptSent+1))
}

func promptTooLong() error {
	return fmt.Errorf("the prompt is too long for intake to read in one turn: as intake sends it, with each line and quote marked, "+
		"it may be %d bytes at most; nothing was made", maxPromptSent)
}

// sentSize is how many bytes text takes as intake sends it.
func sentSize(text []byte) int {
	var lines []intakeLine
	for i, l := range strings.Split(strings.TrimSuffix(string(text), "\n"), "\n") {
		lines = append(lines, intakeLine{i + 1, strings.TrimSuffix(l, "\r")})
	}
	encoded := func(v any) []byte {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if err := e.Encode(v); err != nil {
			panic(err) // only numbers and strings are given
		}
		return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
	}
	return len(encoded(string(encoded(lines))))
}
