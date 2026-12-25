package cli

// A run of Centurion has an empty home. What its steps need of the person's is
// read here, by the command they type, and goes with the run's input. No home,
// configuration or credential of theirs does.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"time"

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
	b, err := json.Marshal(users)
	input["git"] = string(b)
	return err
}

// toolCaches is where the tools that the evals of a build run keep what they
// fetch and build, which is under the person's home when nothing names it. The
// names are those the build's grant allows.
func toolCaches() map[string]string {
	out := map[string]string{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "env", "-json", "GOCACHE", "GOMODCACHE")
	// In no module, and with nothing downloaded to answer.
	cmd.Dir, cmd.Env = os.TempDir(), append(os.Environ(), "GOTOOLCHAIN=local")
	var said map[string]string
	if b, err := cmd.Output(); err == nil && json.Unmarshal(b, &said) == nil {
		for name, path := range said {
			if filepath.IsAbs(path) || path == "off" {
				out[name] = path
			}
		}
	}
	rustup := os.Getenv("RUSTUP_HOME")
	if home, err := os.UserHomeDir(); rustup == "" && err == nil {
		rustup = filepath.Join(home, ".rustup")
	}
	if info, err := os.Stat(rustup); filepath.IsAbs(rustup) && err == nil && info.IsDir() {
		out["RUSTUP_HOME"] = rustup
	}
	return out
}
