package centurion

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfiguredDatabaseIsReadAsCenturionReadsIt(t *testing.T) {
	dir := t.TempDir()
	standard := filepath.Join(dir, "data", "centurion.db")
	for text, want := range map[string]string{
		"": standard,
		"[daemon]\ndatabase = \"other/c.db\" # here\n":           filepath.Join(dir, "other", "c.db"),
		"[daemon] # the daemon\ndatabase=\"/srv/c.db\"\n":        "/srv/c.db",
		"[claude]\ndatabase = \"not/this.db\"\n[daemon]\n":       standard,
		"[workflow_folder.\"forma\"]\npath = \"/x/workflows\"\n": standard,
	} {
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := configuredDatabase(dir); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

// A Centurion without workflow convert takes no manifest of the form Forma's
// are in. It answers the help of an unknown command with the help of its
// group, and succeeds. Forma says which Centurion it needs before it installs.
func TestAnOldCenturionIsNamedBeforeInstalling(t *testing.T) {
	for _, c := range []struct {
		name, help string
		want       error
	}{
		{"before the new form", "Usage: centurion workflow [OPTIONS] <command>", ErrTooOld},
		{"with it", "Usage: centurion workflow convert [OPTIONS] <folder>", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			program := filepath.Join(dir, "centurion")
			script := "#!/bin/sh\necho \"$4 $5\" >> \"$(dirname \"$0\")/asked\"\n" +
				"case \"$5\" in\nlist) echo '{\"format\": \"centurion.workflows.v1\"}' ;;\n" +
				"convert) echo '" + c.help + "' ;;\n*) exit 2 ;;\nesac\n"
			if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			installed := &Centurion{Program: program, Database: filepath.Join(dir, "centurion.db")}
			if _, err := installed.Workflows(t.Context()); !errors.Is(err, c.want) {
				t.Fatal(err)
			}
			asked, err := os.ReadFile(filepath.Join(dir, "asked"))
			if err != nil || strings.Contains(string(asked), "install") {
				t.Fatal(string(asked), err)
			}
		})
	}
}
