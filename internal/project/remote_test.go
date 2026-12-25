package project

import "testing"

func TestPublicRemote(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/o/r.git":         "https://github.com/o/r.git",
		"https://u:ghp_token@github.com/o/r": "https://github.com/o/r",
		"https://ghp_token@github.com/o/r":   "https://github.com/o/r",
		"HTTPS://u:secret@host/r?token=x#y":  "https://host/r",
		"git+https://u:secret@host/r":        "git+https://host/r",
		"ssh://git:secret@host:2222/o/r":     "ssh://git@host:2222/o/r",
		"git@github.com:o/r.git":             "git@github.com:o/r.git",
		"file:///srv/r.git":                  "",
		"FILE:///srv/r.git":                  "",
		"file:/srv/r.git":                    "",
		"/srv/r.git":                         "",
		"../r":                               "",
		"r":                                  "",
		"./a:b":                              "",
		"C:/repos/r":                         "",
		"ext::sh -c x":                       "",
		"https://u:p%zz@host/r":              "",
		"https://host/r\nhttps://other/r":    "",
	} {
		if got := publicRemote(in); got != want {
			t.Errorf("publicRemote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRemoteKey(t *testing.T) {
	const want = "github.com/o/r"
	for _, in := range []string{
		"https://github.com/o/r", "https://github.com/o/r.git", "https://GitHub.com/o/r/",
		"ssh://git@github.com/o/r.git", "ssh://git@github.com:22/o/r", "git@github.com:o/r.git", "github.com:/o/r",
	} {
		if got := remoteKey(in); got != want {
			t.Errorf("remoteKey(%q) = %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{"", "file:///o/r", "/o/r", "https://github.com/"} {
		if got := remoteKey(in); got != "" {
			t.Errorf("remoteKey(%q) = %q, want none", in, got)
		}
	}
	if remoteKey("https://github.com/o/other") == want || remoteKey("https://host:3000/o/r") == remoteKey("https://host:3001/o/r") {
		t.Error("two remotes share a key")
	}
}
