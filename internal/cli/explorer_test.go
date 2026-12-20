package cli

import (
	"net/http"
	"testing"
	"testing/fstest"
)

func TestPackagedExplorer(t *testing.T) {
	s, _ := lendingDesk(t)
	s.viewer = fstest.MapFS{
		"index.html":          {Data: []byte("viewer")},
		"prototype.js":        {Data: []byte("bundle")},
		"centurion-runs.json": {Data: []byte("private")},
	}
	for url, want := range map[string]string{"/": "viewer", "/index.html": "viewer", "/prototype.html": "viewer", "/prototype.js": "bundle"} {
		w := ask(s, http.MethodGet, url, "")
		wantStatus(t, w, http.StatusOK)
		if w.Body.String() != want {
			t.Errorf("%s returned %q", url, w.Body.String())
		}
	}
	for _, url := range []string{"/classic.html", "/centurion-runs.json", "/../index.html"} {
		wantStatus(t, ask(s, http.MethodGet, url, ""), http.StatusNotFound)
	}
}
