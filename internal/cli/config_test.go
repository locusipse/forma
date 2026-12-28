package cli

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/settings"
)

// configHome is a home of its own with no override set and nobody at a
// terminal. It returns the settings file.
func configHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FORMA_HOME", home)
	for _, name := range []string{"FORMA_PLANAR", "CENTURION", "FORMA_INSTALLED_CENTURION"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	answers(t, "")
	return filepath.Join(home, settings.FileName)
}

// answers puts a person at the terminal who types text, or nobody for "".
func answers(t *testing.T, text string) {
	t.Helper()
	old := person
	t.Cleanup(func() { person = old })
	person = func() io.Reader {
		if text == "" {
			return nil
		}
		return strings.NewReader(text)
	}
}

const written = `# kept
note = "mine" # an unknown key

[extract]
max_read = 9000 # per turn
# about what follows

[other]
x = "a"
`

func TestConfigSetKeepsTheRestOfTheFile(t *testing.T) {
	file := configHome(t)
	if err := os.WriteFile(file, []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "config", "set", "extract.max_read", "12000")
	mustRun(t, "config", "set", "extract.depth", "parts")
	want := strings.Replace(written, "max_read = 9000 # per turn\n", "max_read = 12000 # per turn\ndepth = \"parts\"\n", 1)
	if got := readFile(t, file); got != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v %v", info.Mode(), err)
	}
}

func TestConfigRefusedValueChangesNothing(t *testing.T) {
	file := configHome(t)
	answers(t, "yes\n")
	for _, c := range [][2]string{
		{"extract.max_cost", "51"}, {"extract.max_cost", "NaN"}, {"extract.max_read", "9000.5"},
		{"extract.depth", "all"}, {"planar", "planar"}, {"centurion", "off"}, {"nothing", "1"},
	} {
		code, _, errw := run("config", "set", c[0], c[1])
		if code != ExitProblems || !strings.Contains(errw, "nothing was changed") {
			t.Errorf("%v: exit %d %q", c, code, errw)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
}

func TestConfigWideningNeedsAPerson(t *testing.T) {
	file := configHome(t)
	code, _, errw := run("config", "set", "extract.max_cost", "20")
	if code != ExitWaiting || !strings.Contains(errw, "forma config set extract.max_cost 20") {
		t.Errorf("nobody there: exit %d %q", code, errw)
	}
	answers(t, "y\n")
	if code, _, _ := run("config", "set", "extract.max_cost", "20"); code != ExitProblems {
		t.Errorf("not agreed: exit %d", code)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
	answers(t, "yes\n")
	mustRun(t, "config", "set", "extract.max_cost", "20")
	if got := readFile(t, file); got != "[extract]\nmax_cost = 20\n" {
		t.Errorf("file %q", got)
	}
}

// The listing is a contract with programs that read it: testdata/contract holds
// one, and a change to it changes what they must read.
func TestTheContractOfTheSettings(t *testing.T) {
	file := configHome(t)
	t.Setenv("FORMA_PLANAR", "off")
	t.Setenv("FORMA_INSTALLED_CENTURION", "/installed/centurion")
	if err := os.WriteFile(file, []byte("[extract]\nmax_cost = 20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errw := run("config", "list", "--json")
	if code != ExitOK {
		t.Fatalf("exit %d %q", code, errw)
	}
	out = strings.ReplaceAll(out, file, "HOME/config.toml")
	golden := filepath.Join(contractDir, "config.json")
	if *update {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := readFile(t, golden); out != want {
		t.Errorf("config list:\n%s\nwant:\n%s", out, want)
	}
}

func TestConfigCheck(t *testing.T) {
	file := configHome(t)
	mustRun(t, "config", "check")
	if err := os.WriteFile(file, []byte("planar = \"here\"\nnew = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("config", "check", "--json")
	if code != ExitProblems || !strings.Contains(out, `"name": "planar"`) || !strings.Contains(out, `"new"`) {
		t.Errorf("exit %d %s", code, out)
	}
	// A file that cannot be read is not exit 2, which says the command is not
	// known.
	if err := os.WriteFile(file, []byte("a = \"\"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errw := run("config", "list"); code != ExitProblems || !strings.Contains(errw, "multi-line") {
		t.Errorf("exit %d %q", code, errw)
	}
}

func TestConfigStandsForFlagsNotGiven(t *testing.T) {
	file := configHome(t)
	if err := os.WriteFile(file, []byte("[extract]\nmax_cost = 20\ndepth = 'parts'\nmax_read = 9000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	depth, cost, read := "features", 10.0, 60000
	if err := extractSettings(map[string]bool{"max-read": true}, &depth, &cost, &read); err != nil {
		t.Fatal(err)
	}
	if depth != "parts" || cost != 20 || read != 60000 {
		t.Errorf("%s %v %v", depth, cost, read)
	}
}

func TestConfigPlanarIsUsedWithoutTheVariable(t *testing.T) {
	file := configHome(t)
	bin := t.TempDir()
	said := filepath.Join(bin, "ran")
	if err := os.WriteFile(filepath.Join(bin, "planar"), []byte("#!/bin/sh\n: > '"+said+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, value := range []string{"off", "not a path"} {
		if err := os.WriteFile(file, []byte("planar = \""+value+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustRun(t, "project", "list")
		if _, err := os.Stat(said); !os.IsNotExist(err) {
			t.Fatalf("planar = %q: planar was run", value)
		}
	}
}

// A set that cannot be written without breaking the file is refused before
// anyone is asked, and changes nothing.
func TestConfigSetThatWouldBreakTheFileIsRefused(t *testing.T) {
	file := configHome(t)
	answers(t, "yes\n")
	for _, text := range []string{"extract = 5\n", "x = [\n[\"b\"]\n]\n", "extract = { max_cost = 5 }\n"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, errw := run("config", "set", "extract.max_cost", "20")
		if code != ExitProblems || !strings.Contains(errw, "nothing was changed") || strings.Contains(errw, "Type yes") {
			t.Errorf("%q: exit %d %q", text, code, errw)
		}
		if got := readFile(t, file); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
}

// A number that TOML does not have is refused: written, the file could not be
// read again.
func TestConfigRefusesANumberTomlDoesNotHave(t *testing.T) {
	file := configHome(t)
	answers(t, "yes\n")
	for _, c := range [][2]string{{"extract.max_cost", ".5"}, {"extract.max_cost", "0x1p3"}, {"extract.max_read", "09000"}} {
		if code, _, errw := run("config", "set", c[0], c[1]); code != ExitProblems {
			t.Errorf("%v: exit %d %q", c, code, errw)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
}

// The planar the settings name is the one forma runs.
func TestConfigPlanarNamesTheProgramThatIsRun(t *testing.T) {
	file := configHome(t)
	bin := t.TempDir()
	said := filepath.Join(bin, "ran")
	program := filepath.Join(bin, "other-planar")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n: > '"+said+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()+string(os.PathListSeparator)+"/usr/bin:/bin")
	if err := os.WriteFile(file, []byte("planar = \""+program+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "project", "list")
	if _, err := os.Stat(said); err != nil {
		t.Errorf("the named planar was not run: %v", err)
	}
}

func TestConfigUnsetRemovesTheLineAndKeepsTheRest(t *testing.T) {
	file := configHome(t)
	if err := os.WriteFile(file, []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	// A setting that widens nothing needs nobody. The comment on the line goes
	// with it, and is shown.
	if _, out, _ := run("config", "unset", "extract.max_read"); !strings.Contains(out, "with any comment on it: max_read = 9000 # per turn") {
		t.Errorf("said %q", out)
	}
	want := strings.Replace(written, "max_read = 9000 # per turn\n", "", 1)
	if got := readFile(t, file); got != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	code, out, errw := run("config", "unset", "extract.max_read")
	if code != ExitOK || !strings.Contains(out, "is not set") || readFile(t, file) != want {
		t.Errorf("again: exit %d %q %q", code, out, errw)
	}
	if code, _, _ := run("config", "unset", "note"); code != ExitProblems {
		t.Errorf("not a setting: exit %d", code)
	}
}

func TestConfigUnsetOfAWideningSettingNeedsAPerson(t *testing.T) {
	file := configHome(t)
	// What is not set needs nobody, and makes no file.
	mustRun(t, "config", "unset", "extract.max_cost")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
	const set = "[extract]\nmax_cost = 5\n"
	if err := os.WriteFile(file, []byte(set), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errw := run("config", "unset", "extract.max_cost")
	if code != ExitWaiting || !strings.Contains(errw, "forma config unset extract.max_cost") {
		t.Errorf("nobody there: exit %d %q", code, errw)
	}
	answers(t, "no\n")
	if code, _, _ := run("config", "unset", "extract.max_cost"); code != ExitProblems || readFile(t, file) != set {
		t.Errorf("not agreed: exit %d %q", code, readFile(t, file))
	}
	answers(t, "yes\n")
	mustRun(t, "config", "unset", "extract.max_cost")
	if got := readFile(t, file); got != "[extract]\n" {
		t.Errorf("file %q", got)
	}
	if err := os.WriteFile(file, []byte(set+"not a line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errw := run("config", "unset", "extract.max_cost"); code != ExitProblems || !strings.Contains(errw, "config.toml:3:") {
		t.Errorf("unreadable: exit %d %q", code, errw)
	}
}

// The installed default ranks below the file, and CENTURION above both.
func TestConfigAnInstalledCenturionRanksBelowTheFile(t *testing.T) {
	file := configHome(t)
	bin := t.TempDir()
	named := func(name string) string {
		program := filepath.Join(bin, name)
		if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return program
	}
	installed, mine, variable := named("installed"), named("mine"), named("variable")
	t.Setenv("FORMA_INSTALLED_CENTURION", installed)
	uses := func(program, source string) {
		t.Helper()
		c, err := findCenturion()
		if err != nil || c.Program != program {
			t.Errorf("%v %v, want %s", c, err, program)
		}
		if _, out, _ := run("config", "list"); !regexp.MustCompile(`centurion +` + regexp.QuoteMeta(program) + ` +` + source + ` `).MatchString(out) {
			t.Errorf("list, want %s %s:\n%s", program, source, out)
		}
	}
	uses(installed, "installed FORMA_INSTALLED_CENTURION")
	if err := os.WriteFile(file, []byte("centurion = \""+mine+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	uses(mine, "file")
	t.Setenv("CENTURION", variable)
	uses(variable, "env CENTURION")
	// A missing installed default is a problem only when it is the one in use.
	t.Setenv("FORMA_INSTALLED_CENTURION", filepath.Join(bin, "gone"))
	mustRun(t, "config", "check")
	os.Unsetenv("CENTURION")
	mustRun(t, "config", "check")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run("config", "check"); code != ExitProblems || !strings.Contains(out, "refused (installed)") {
		t.Errorf("check: exit %d %q", code, out)
	}
}
