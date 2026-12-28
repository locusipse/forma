// Package settings holds what a person can set for Forma on this machine: the
// file config.toml of Forma's home, the environment variables that override
// it, and the checks of both.
package settings

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/atomicfile"
)

// FileName is the settings file in Forma's home.
const FileName = "config.toml"

// Format names the shape of the documents List and Check give.
const Format = "config.v1"

// Off turns off the use of a program.
const Off = "off"

// Names of the settings.
const (
	Planar     = "planar"
	Centurion  = "centurion"
	MaxCost    = "extract.max_cost"
	MaxRead    = "extract.max_read"
	Depth      = "extract.depth"
	planarEnv  = "FORMA_PLANAR"
	programEnv = "CENTURION"
	// InstalledCenturion is set by what installed Forma: the program to use
	// when neither CENTURION nor the settings file names one.
	InstalledCenturion = "FORMA_INSTALLED_CENTURION"
)

// Allowed says which values a setting takes.
type Allowed struct {
	Choices []string `json:"choices,omitempty"`
	Min     float64  `json:"min,omitempty"`
	Max     float64  `json:"max,omitempty"`
	Note    string   `json:"note,omitempty"`
}

func (a Allowed) String() string {
	switch {
	case len(a.Choices) > 0:
		return strings.Join(a.Choices, ", ")
	case a.Max > 0:
		return fmt.Sprintf("%v to %v", a.Min, a.Max)
	}
	return a.Note
}

type setting struct {
	name, kind, standard string
	env                  string // the variable that overrides the file, if any
	installed            string // the variable the file overrides, if any
	allowed              Allowed
	widens               string // what it widens; "" when it widens nothing
}

// all are the settings. An empty default of a program means it is found on PATH.
var all = []setting{
	{name: Centurion, kind: "program", env: programEnv, installed: InstalledCenturion, allowed: Allowed{Note: "an absolute path of a program"},
		widens: "it is a program Forma runs"},
	{name: Depth, kind: "choice", standard: "features", allowed: Allowed{Choices: []string{"systems", "parts", "features"}}},
	{name: MaxCost, kind: "money", standard: "10", allowed: Allowed{Min: 0.05, Max: 50},
		widens: "it is the most an extract may spend, in USD"},
	{name: MaxRead, kind: "integer", standard: "60000", allowed: Allowed{Min: 8000, Max: 150000}},
	{name: Planar, kind: "program", env: planarEnv, allowed: Allowed{Note: "an absolute path of a program, or off"},
		widens: "it is a program Forma runs"},
}

func find(name string) (setting, error) {
	for _, s := range all {
		if s.name == name {
			return s, nil
		}
	}
	return setting{}, fmt.Errorf("there is no setting %q", name)
}

// check refuses a value the settings file may not hold.
func (s setting) check(value string) error {
	refused := fmt.Errorf("%s takes %s, not %q", s.name, s.allowed, value)
	if strings.ContainsFunc(value, unicode.IsControl) || !utf8.ValidString(value) {
		return refused
	}
	switch s.kind {
	case "choice":
		if !slices.Contains(s.allowed.Choices, value) {
			return refused
		}
	case "money", "integer":
		v, err := strconv.ParseFloat(value, 64)
		if !wholeNumber.MatchString(value) || err != nil || v < s.allowed.Min || v > s.allowed.Max {
			return refused
		}
		if _, err := strconv.Atoi(value); s.kind == "integer" && err != nil {
			return refused
		}
	case "program":
		if s.name == Planar && value == Off {
			return nil
		}
		info, err := os.Stat(value)
		if !filepath.IsAbs(value) || err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			return refused
		}
	}
	return nil
}

// fromEnv is the value the environment gives, when it gives one. A
// FORMA_PLANAR that is set and empty is off; an empty CENTURION is not set.
func (s setting) fromEnv() (string, bool) {
	if s.env == "" {
		return "", false
	}
	value, set := os.LookupEnv(s.env)
	if s.name == Planar && set && value == "" {
		return Off, true
	}
	return value, set && value != ""
}

// fromInstall is the installed default, "" when there is none.
func (s setting) fromInstall() string {
	if s.installed == "" {
		return ""
	}
	return os.Getenv(s.installed)
}

// checkEnv refuses an override that cannot work: CENTURION may name a program
// on PATH, and FORMA_PLANAR is an absolute path or off.
func (s setting) checkEnv(value string) error {
	switch {
	case s.name == Centurion:
		if _, err := exec.LookPath(value); err != nil {
			return fmt.Errorf("%s names %q, which is not a program that can be run", s.env, value)
		}
	case s.check(value) != nil:
		return fmt.Errorf("%s takes %s, not %q", s.env, s.allowed, value)
	}
	return nil
}

// Path is the settings file of the home.
func Path(home string) string { return filepath.Join(home, FileName) }

// Value is the value of a setting in the file of the home, checked; "" when the
// file does not set it. The environment is the caller's to read first.
func Value(home, name string) (string, error) {
	s, err := find(name)
	if err != nil {
		return "", err
	}
	f, err := load(Path(home))
	if err != nil {
		return "", err
	}
	e, set := f.entries[name]
	if !set {
		return "", nil
	}
	if err := s.check(e.value); err != nil {
		return "", fmt.Errorf("%s: %w; see forma config check", Path(home), err)
	}
	return e.value, nil
}

// An Entry is one setting as it is now.
type Entry struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Default string `json:"default"`
	Value   string `json:"value"`
	Source  string `json:"source"` // default, installed, file or env
	Env     string `json:"env"`
	// InstalledEnv names the variable of an installed default.
	InstalledEnv string  `json:"installed_env,omitempty"`
	Allowed      Allowed `json:"allowed"`
	Widens       bool    `json:"widens"`
}

// A Listing is every setting of the home.
type Listing struct {
	Format   string  `json:"format"`
	File     string  `json:"file"`
	Settings []Entry `json:"settings"`
}

// List gives every setting, its value and where that is set.
func List(home string) (Listing, error) {
	listing := Listing{Format: Format, File: Path(home)}
	f, err := load(listing.File)
	if err != nil {
		return listing, err
	}
	for _, s := range all {
		entry := Entry{Name: s.name, Kind: s.kind, Default: s.standard, Value: s.standard, Source: "default",
			Env: s.env, InstalledEnv: s.installed, Allowed: s.allowed, Widens: s.widens != ""}
		if value := s.fromInstall(); value != "" {
			entry.Value, entry.Source = value, "installed"
		}
		if e, set := f.entries[s.name]; set {
			entry.Value, entry.Source = e.value, "file"
		}
		if value, set := s.fromEnv(); set {
			entry.Value, entry.Source = value, "env"
		}
		listing.Settings = append(listing.Settings, entry)
	}
	return listing, nil
}

// A Problem is a value that is refused.
type Problem struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Problem string `json:"problem"`
}

// A Report is what Check found.
type Report struct {
	Format   string    `json:"format"`
	File     string    `json:"file"`
	Problems []Problem `json:"problems"`
	// Unknown are keys of the file that are no setting. They are kept.
	Unknown []string `json:"unknown"`
}

// Check checks every value of the file and of the environment.
func Check(home string) (Report, error) {
	report := Report{Format: Format, File: Path(home), Problems: []Problem{}, Unknown: []string{}}
	f, err := load(report.File)
	if err != nil {
		return report, err
	}
	for _, s := range all {
		// An installed default is used only when nothing of the person's
		// stands above it.
		_, inFile := f.entries[s.name]
		_, inEnv := s.fromEnv()
		if value := s.fromInstall(); value != "" && !inFile && !inEnv {
			if _, err := exec.LookPath(value); err != nil {
				report.Problems = append(report.Problems, Problem{s.name, "installed",
					fmt.Sprintf("%s names %q, which is not a program that can be run", s.installed, value)})
			}
		}
		if e, set := f.entries[s.name]; set {
			if err := s.check(e.value); err != nil {
				report.Problems = append(report.Problems, Problem{s.name, "file", err.Error()})
			}
		}
		if value, set := s.fromEnv(); set {
			if err := s.checkEnv(value); err != nil {
				report.Problems = append(report.Problems, Problem{s.name, "env", err.Error()})
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(f.entries)) {
		if _, err := find(name); err != nil {
			report.Unknown = append(report.Unknown, name)
		}
	}
	return report, nil
}

// quote is a value without control characters as a TOML string.
func quote(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

// A Change is one value that was checked and is not written yet.
type Change struct {
	Name, Value string
	// Widens says what the setting widens, "" when it widens nothing: a
	// person has to agree to such a change.
	Widens string
	// Overridden names the variable that is set and wins over the file.
	Overridden string

	path, written string
	unset         bool
	// Line is what an unset removes, a comment on that line with it.
	Line string
}

// Prepare checks a value and writes nothing.
func Prepare(home, name, value string) (Change, error) {
	s, err := find(name)
	if err != nil {
		return Change{}, err
	}
	if err := s.check(value); err != nil {
		return Change{}, err
	}
	c := Change{Name: name, Value: value, Widens: s.widens, path: Path(home), written: value}
	if s.kind != "money" && s.kind != "integer" {
		c.written = quote(value)
	}
	if _, set := s.fromEnv(); set {
		c.Overridden = s.env
	}
	// What would stop the write is found now, before anyone is asked.
	if _, _, err := c.next(); err != nil {
		return Change{}, err
	}
	return c, nil
}

// Unset checks that a setting can be taken out of the file and writes nothing.
// set is false when the file does not set it.
func Unset(home, name string) (change Change, set bool, err error) {
	s, err := find(name)
	if err != nil {
		return Change{}, false, err
	}
	c := Change{Name: name, Widens: s.widens, path: Path(home), unset: true}
	if _, overridden := s.fromEnv(); overridden {
		c.Overridden = s.env
	}
	f, err := load(c.path)
	if err != nil {
		return Change{}, false, err
	}
	if _, set = f.entries[name]; !set {
		return c, false, nil
	}
	c.Line = f.line(name)
	if _, _, err := c.next(); err != nil {
		return Change{}, false, err
	}
	return c, true, nil
}

// next is the file the change writes, which for a link is where it leads, and
// what it then holds.
func (c Change) next() (string, []byte, error) {
	path, err := target(c.path)
	if err != nil {
		return "", nil, err
	}
	f, err := load(path)
	if err != nil {
		return "", nil, err
	}
	if c.unset {
		data, err := f.unset(c.Name)
		return path, data, err
	}
	data, err := f.set(c.Name, c.written)
	return path, data, err
}

// Write writes the change and returns the file.
func (c Change) Write() (string, error) {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return "", err
	}
	path, err := target(c.path)
	if err != nil {
		return "", err
	}
	unlock, err := lock(path)
	if err != nil {
		return "", err
	}
	defer unlock()
	path, data, err := c.next()
	if err != nil {
		return "", err
	}
	return c.path, atomicfile.Write(path, data)
}
