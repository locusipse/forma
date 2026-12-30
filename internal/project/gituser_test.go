package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhatGitSettingsSayIsReadAndGivenAgain(t *testing.T) {
	home := t.TempDir()
	for name, value := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": "", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_CONFIG_GLOBAL": filepath.Join(home, ".gitconfig")} {
		t.Setenv(name, value)
	}
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must := func(dir string, args ...string) {
		t.Helper()
		if _, err := git(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(t.TempDir(), "code")
	must(home, "init", "-q", dir)
	if got := ReadGitUser(dir); got != (GitUser{}) {
		t.Fatalf("with no settings: %+v", got)
	}
	// Git's default ignore file, and an identity of this repository's own.
	ignore := filepath.Join(home, ".config", "git", "ignore")
	write(ignore, "*.local\n")
	write(filepath.Join(home, ".gitconfig"), "[user]\nname = Ada\nemail = ada@home.test\n")
	must(dir, "config", "user.email", "ada@work.test")
	want := GitUser{"Ada", "ada@work.test", "Ada", "ada@work.test", ignore, ""}
	got := ReadGitUser(dir)
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	named := filepath.Join(home, "patterns")
	write(named, "*.local\n")
	write(filepath.Join(home, ".gitconfig"), "[core]\nexcludesFile = ~/patterns\n")
	if got := ReadGitUser(dir).Ignore; got != named {
		t.Fatalf("ignore file %q, want %q", got, named)
	}

	// As in a run: nothing of the home is read, and what was given is used.
	empty := t.TempDir()
	t.Setenv("HOME", empty)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	must(dir, "config", "--unset", "user.email")
	write(filepath.Join(dir, "notes.local"), "x\n")
	if CanCommit(dir) == nil {
		t.Fatal("an identity with none given")
	}
	GiveGitUsers(map[string]GitUser{dir: got})
	t.Cleanup(func() { given = nil })
	if err := CanCommit(dir); err != nil {
		t.Fatal(err)
	}
	if said, err := git(dir, "status", "--porcelain"); err != nil || said != "" {
		t.Fatalf("status %q %v", said, err)
	}
	if said, err := quietGit(dir, "var", "GIT_COMMITTER_IDENT"); err != nil || said[:len("Ada <ada@work.test>")] != "Ada <ada@work.test>" {
		t.Fatalf("committer %q %v", said, err)
	}
	// An email set to nothing is an identity to git, and stays one in a run.
	given = nil
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	write(filepath.Join(home, ".gitconfig"), "[user]\nname = Ada\nemail =\n")
	got = ReadGitUser(dir)
	if err := CanCommit(dir); err != nil || got.AuthorName != "Ada" || got.AuthorEmail != "" {
		t.Fatalf("with an empty email: %+v %v", got, err)
	}
	t.Setenv("HOME", empty)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	GiveGitUsers(map[string]GitUser{dir: got})
	if err := CanCommit(dir); err != nil {
		t.Fatal(err)
	}
}

// A step is given the git settings of a folder, and commits in projects that it
// makes below it.
func TestTheSettingsGivenForAFolderReachWhatIsBelowIt(t *testing.T) {
	above := t.TempDir()
	home, near := filepath.Join(above, "home"), filepath.Join(above, "home", "projects", "near")
	made := filepath.Join(near, "deeper")
	if err := os.MkdirAll(made, 0o755); err != nil {
		t.Fatal(err)
	}
	old := given
	t.Cleanup(func() { given = old })
	GiveGitUsers(map[string]GitUser{home: {AuthorName: "of the home"}, near: {AuthorName: "of the near one"}})
	for folder, want := range map[string]string{home: "of the home", filepath.Join(home, "projects"): "of the home",
		near: "of the near one", made: "of the near one"} {
		if u, ok := givenFor(folder); !ok || u.AuthorName != want {
			t.Errorf("%s: %q, %v", folder, u.AuthorName, ok)
		}
	}
	if u, ok := givenFor(above); ok {
		t.Errorf("%s was not given: %v", above, u)
	}
}

// A repository or project made by a step starts on the branch the person's
// settings name, as one they make themselves does.
func TestARunsNewRepositoryStartsOnThePersonsBranch(t *testing.T) {
	root := t.TempDir()
	home, empty := filepath.Join(root, "home"), filepath.Join(root, "empty")
	code := filepath.Join(root, "code")
	for _, dir := range []string{home, empty, code} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	config := "[user]\nname = Ada\nemail = ada@home.test\n[init]\ndefaultBranch = trunk\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": "", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_CONFIG_GLOBAL": filepath.Join(home, ".gitconfig")} {
		t.Setenv(name, value)
	}
	user := ReadGitUser(code)

	// As in a run: nothing of the home is read, and what was given is used.
	t.Setenv("HOME", empty)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	old := given
	t.Cleanup(func() { given = old })
	GiveGitUsers(map[string]GitUser{code: user})

	repository := filepath.Join(code, "made")
	if err := os.Mkdir(repository, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Init(repository); err != nil {
		t.Fatal(err)
	}
	made, err := (Home{Dir: code}).Create(repository, "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{repository, made.Dir} {
		if branch, err := git(dir, "symbolic-ref", "--short", "HEAD"); err != nil || branch != "trunk" {
			t.Errorf("%s is on %q, %v", dir, branch, err)
		}
	}
}
