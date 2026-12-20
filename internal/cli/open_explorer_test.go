package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExplorerCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if code, out, _ := run("explorer", "--help"); code != 0 || !strings.Contains(out, "forma explorer") {
		t.Fatal(code, out)
	}
	if code, _, msg := run("explorer"); code == 0 || !strings.Contains(msg, "forma serve") {
		t.Fatal(code, msg)
	}
	if err := os.WriteFile(filepath.Join(dir, "ctrn"), []byte(`#!/bin/sh
test -x "$CTRN_FORMA_BIN" || exit 9
printf '%s\n' "$@"
`), 0700); err != nil {
		t.Fatal(err)
	}
	code, out, msg := run("explorer", "--no-open", "my project")
	if code != 0 || out != "forma\nexplorer\n--no-open\nmy project\n" {
		t.Fatal(code, out, msg)
	}
}
