package project

import (
	"strings"
	"testing"
)

func TestNoRepositoryIsMadeInARoot(t *testing.T) {
	h := Home{Dir: t.TempDir()}
	if err := h.MayInit(t.Context(), "/", t.TempDir()); err == nil || !strings.Contains(err.Error(), "the root of the file system") {
		t.Error(err)
	}
}

func TestRepositoryNames(t *testing.T) {
	for folder, want := range map[string]string{"app": "app", "my app": "my-app", ".dot": "dot", "-x": "x", "日本": "repository"} {
		if got := RepositoryName(folder); got != want {
			t.Errorf("%q: %q, want %q", folder, got, want)
		}
	}
}
