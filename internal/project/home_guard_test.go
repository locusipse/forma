package project

import (
	"os/user"
	"path/filepath"
	"testing"
)

// Under a test the person's own home is not opened, however it is named.
func TestATestCannotOpenThePersonsHome(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	for name, env := range map[string][2]string{
		"named":   {filepath.Join(account.HomeDir, ".forma"), t.TempDir()},
		"default": {"", account.HomeDir},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(HomeVariable, env[0])
			t.Setenv("HOME", env[1])
			defer func() {
				if recover() == nil {
					t.Error("the person's home was given to a test")
				}
			}()
			DefaultHome()
		})
	}
}
