package project

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
)

// A Semver is a project's version, MAJOR.MINOR.PATCH.
type Semver struct{ Major, Minor, Patch int }

// firstVersion is that of a new project.
var firstVersion = Semver{0, 1, 0}

var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

// ParseSemver reads MAJOR.MINOR.PATCH.
func ParseSemver(s string) (Semver, error) {
	m := semverPattern.FindStringSubmatch(s)
	if m == nil {
		return Semver{}, fmt.Errorf("%q is not a version MAJOR.MINOR.PATCH", s)
	}
	var n [3]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1]) // at most nine digits
	}
	return Semver{n[0], n[1], n[2]}, nil
}

func (v Semver) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Compare is -1, 0 or 1 as v is lower than, equal to or higher than w.
func (v Semver) Compare(w Semver) int {
	return cmp.Or(cmp.Compare(v.Major, w.Major), cmp.Compare(v.Minor, w.Minor), cmp.Compare(v.Patch, w.Patch))
}

// MarshalText and UnmarshalText write a Semver as its text in JSON.
func (v Semver) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

func (v *Semver) UnmarshalText(b []byte) (err error) {
	*v, err = ParseSemver(string(b))
	return err
}

func (m manifest) versionText() string {
	if m.ProjectVersion == nil {
		return ""
	}
	return m.ProjectVersion.String()
}
