package project

import (
	"regexp"
	"strings"
)

// plainWord is a word a shell takes as it is, and a command does not take as a flag.
var plainWord = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_./][\p{L}\p{M}\p{N}_./-]*$`)

// ShellWord is a word of a command that is printed for a person to paste into a
// shell: quoted unless it is plain.
func ShellWord(word string) string {
	if plainWord.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
