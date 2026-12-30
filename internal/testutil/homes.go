package testutil

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Run is the body of a TestMain: the tests of a package run with homes of
// their own, so that one that gives none meets no home of the person's.
func Run(m *testing.M) int {
	root, err := os.MkdirTemp("", "forma-test-homes-*")
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err == nil {
		err = os.Mkdir(filepath.Join(root, "home"), 0o700)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(root)
	for name, folder := range map[string]string{"HOME": "home", "FORMA_HOME": "forma", "PLANAR_HOME": "planar", "CENTURION_HOME": "centurion"} {
		os.Setenv(name, filepath.Join(root, folder))
	}
	for _, name := range []string{"CENTURION", "CENTURION_DATABASE", "FORMA_INSTALLED_CENTURION", "CTRN_CONTROL",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "GIT_CONFIG_GLOBAL"} {
		os.Unsetenv(name)
	}
	// No test meets the person's Planar: it is off until a test gives one.
	os.Setenv("FORMA_PLANAR", "off")
	return m.Run()
}
