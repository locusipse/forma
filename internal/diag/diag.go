// Package diag holds what every reader of Forma's graph files reports: a
// place in a file, a severity and a problem.
package diag

import "fmt"

// Loc is a place in a source file. Line and Col start at 1.
type Loc struct {
	File string
	Line int
	Col  int
}

func (l Loc) String() string { return fmt.Sprintf("%s:%d:%d", l.File, l.Line, l.Col) }

// Severity says whether a problem fails a check.
type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
)

// Problem is one finding about the sources.
type Problem struct {
	Loc      Loc      `json:"-"`
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Msg      string   `json:"message"`
}

func (p Problem) String() string {
	return fmt.Sprintf("%s: %s: %s [%s]", p.Loc, p.Severity, p.Msg, p.Code)
}
