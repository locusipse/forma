package cli

// A run of Centurion has an empty home. What its steps need of the person's is
// read here, by the command they type, and goes with the run's input. No home,
// configuration or credential of theirs does.

import (
	"encoding/json"

	"github.com/locusipse/forma/internal/project"
)

// withGitUsers adds "git" to a run's input: the person's identity and ignore
// file in each repository of the project and in the other folders named.
func withGitUsers(input map[string]any, p project.Project, folders ...string) error {
	for _, r := range p.Repositories {
		if r.Path != "" {
			folders = append(folders, r.Path)
		}
	}
	users := map[string]project.GitUser{}
	for _, dir := range folders {
		users[dir] = project.ReadGitUser(dir)
	}
	return giveInInput(input, users)
}

// withGitIdentity adds "git" to a run's input with the person's name and email
// in a folder, and no path of their ignore file: a run that is granted no more
// than the identity.
func withGitIdentity(input map[string]any, folder string) error {
	user := project.ReadGitUser(folder)
	user.Ignore, user.DefaultBranch = "", ""
	return giveInInput(input, map[string]project.GitUser{folder: user})
}

func giveInInput(input map[string]any, users map[string]project.GitUser) error {
	b, err := json.Marshal(users)
	input["git"] = string(b)
	return err
}
