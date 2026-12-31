package cli

// How a message names a command, so that it runs for the person who reads it.
// What installed Forma, or Centurion, may keep it where the PATH does not look.

import (
	"os"
	"os/exec"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
)

// formaRun is the command line "forma <args>" as it runs here: with the launcher
// that started this program, when what installed Forma keeps one and "forma" is
// not it.
func formaRun(args string) string {
	launcher := os.Getenv(launcherEnv)
	if program, err := programPath(); launcher == "" || err != nil || program != launcher {
		return "forma " + args
	}
	return runAs("forma", launcher) + " " + args
}

// centurionRun is the command line "centurion <args>" as it runs here, with the
// program that Forma uses.
func centurionRun(c *centurion.Centurion, args string) string {
	return runAs("centurion", c.Program) + " " + args
}

// runAs is name when that is the program on the PATH, else the program's path as
// a shell reads it.
func runAs(name, program string) string {
	if found, err := exec.LookPath(name); err == nil {
		a, errA := os.Stat(found)
		b, errB := os.Stat(program)
		if errA == nil && errB == nil && os.SameFile(a, b) {
			return name
		}
	}
	return project.ShellWord(program)
}
