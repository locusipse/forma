package centurion

import (
	"os"
	"path/filepath"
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
