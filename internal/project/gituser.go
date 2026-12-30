package project

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A run of Centurion has an empty home, so git there reads nothing of the
// person's configuration. The command that starts the run reads what its steps
// need of it, folder by folder, and a step gives that to its git again.

// A GitUser is what the person's git settings say for one folder.
type GitUser struct {
	AuthorName     string `json:"author_name,omitempty"`
	AuthorEmail    string `json:"author_email,omitempty"`
	CommitterName  string `json:"committer_name,omitempty"`
	CommitterEmail string `json:"committer_email,omitempty"`
	Ignore         string `json:"ignore,omitempty"`         // the file of their ignore patterns
	DefaultBranch  string `json:"default_branch,omitempty"` // what a new repository starts on
}

// given is by folder, links resolved. A step command sets it once.
var given map[string]GitUser

// GiveGitUsers makes git in each of the folders commit, ignore and start a
// repository as the person does there.
func GiveGitUsers(users map[string]GitUser) {
	given = map[string]GitUser{}
	for dir, u := range users {
		if real, err := resolve(dir); err == nil {
			given[real] = u
		}
	}
}

func givenFor(folder string) (GitUser, bool) {
	if len(given) == 0 {
		return GitUser{}, false
	}
	real, err := resolve(folder)
	if err != nil {
		return GitUser{}, false
	}
	// The nearest folder given: a project made while a step runs is below one.
	for {
		if u, ok := given[real]; ok {
			return u, true
		}
		parent := filepath.Dir(real)
		if parent == real {
			return GitUser{}, false
		}
		real = parent
	}
}

// ReadGitUser reads what git settings say in a folder. A part that is not set
// is empty: with no identity there, CanCommit fails.
func ReadGitUser(dir string) GitUser {
	var u GitUser
	ident := func(variable string) (name, email string) {
		said, err := quietGit(dir, "var", variable)
		// "Name <email> seconds zone"
		open, end := strings.LastIndex(said, " <"), strings.LastIndex(said, "> ")
		if err != nil || open < 0 || end < open {
			return "", ""
		}
		return said[:open], said[open+2 : end]
	}
	u.AuthorName, u.AuthorEmail = ident("GIT_AUTHOR_IDENT")
	u.CommitterName, u.CommitterEmail = ident("GIT_COMMITTER_IDENT")
	path, err := git(dir, "config", "--path", "--get", "core.excludesFile")
	if err != nil || path == "" {
		// Git's default.
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			if home, err := os.UserHomeDir(); err == nil {
				base = filepath.Join(home, ".config")
			}
		}
		path = filepath.Join(base, "git", "ignore")
		if _, err := os.Stat(path); err != nil {
			path = ""
		}
	}
	if filepath.IsAbs(path) {
		u.Ignore = path
	}
	u.DefaultBranch, _ = git(dir, "config", "--get", "init.defaultBranch")
	return u
}

// CheckBranch fails when git cannot start a repository on the branch that the
// person's init.defaultBranch names, by starting one. No name is none set.
func CheckBranch(name string) error {
	if name == "" {
		return nil
	}
	dir, err := os.MkdirTemp("", "forma-branch-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if _, err := quietGit(dir, "-c", "init.defaultBranch="+name, "init", "--quiet"); err != nil {
		return fmt.Errorf("git cannot start a repository on your init.defaultBranch %q: set it to a branch name", name)
	}
	return nil
}

// variables is the identity as git takes it from the environment. An email
// may be set to nothing; a name may not, so a name says one was read.
func (u GitUser) variables() []string {
	var out []string
	for _, v := range [][3]string{
		{"AUTHOR", u.AuthorName, u.AuthorEmail}, {"COMMITTER", u.CommitterName, u.CommitterEmail},
	} {
		if v[1] != "" {
			out = append(out, "GIT_"+v[0]+"_NAME="+v[1], "GIT_"+v[0]+"_EMAIL="+v[2])
		}
	}
	return out
}
