package cli

// An onboarding knows a folder by its path and, so that a renamed or replaced
// one is told apart, by the file it is. A record or a run of an earlier Forma
// holds no identity and is taken by its path.

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
)

// folderID names the folder that is at dir now, or is "" when there is none.
func folderID(dir string) string {
	info, err := os.Stat(dir)
	if err != nil {
		return ""
	}
	return identityOf(info)
}

func identityOf(info fs.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fileID(stat)
}

// sameFolder refuses a step of a run that was started for another folder than
// the one at its path now.
func sameFolder(dir, id string) error {
	if id == "" || folderID(dir) == id {
		return nil
	}
	// The run ends with this, so there is none to stop.
	return fmt.Errorf("the folder at %s is not the one this run was started for, which was renamed or replaced; nothing was written. "+
		"Onboard the folder again, by the path it has now", dir)
}

// ofFolder reports whether a run was started for the folder that is at dir now,
// under whatever name.
func ofFolder(dir string, run centurion.Run) bool {
	var input struct {
		FolderID string `json:"folder_id"`
	}
	return json.Unmarshal(run.Input, &input) == nil && input.FolderID != "" && input.FolderID == folderID(dir)
}

// notThisFolder says why an open run that was found for dir cannot be joined,
// and what to do, or is "".
func notThisFolder(dir string, run centurion.Run) string {
	var input struct {
		Project  string `json:"project"`
		FolderID string `json:"folder_id"`
	}
	if json.Unmarshal(run.Input, &input) != nil || input.FolderID == "" {
		return ""
	}
	again := fmt.Sprintf("stop it with %s, then run %s", formaRun("project onboard --stop "+project.ShellWord(dir)),
		formaRun("project onboard "+project.ShellWord(dir)))
	switch {
	case input.FolderID != folderID(dir):
		return fmt.Sprintf("another folder is at %s now than the one run %s was started for. Nothing was changed: %s", dir, run.ID, again)
	case !sameProject(input.Project, dir):
		return fmt.Sprintf("run %s was started when this folder was at %s, and cannot go on here. Nothing was changed: "+
			"give the folder that name again, or %s", run.ID, input.Project, again)
	}
	return ""
}

// tellNotTakenUp says what a record holds undone for another folder that was at
// this path, which is not taken up for this one.
func tellNotTakenUp(h project.Home, dir string, errw io.Writer) {
	r, err := readOnboarding(h, dir)
	if err != nil || r.of(dir) {
		return
	}
	var lines []string
	for _, e := range r.Extract {
		if e.State == extractPending && e.ID != "" {
			// With the limit that was approved for it.
			lines = append(lines, "  "+formaRun(strings.Join(e.args(), " ")))
		}
	}
	if (r.Done || r.Asked == "") && lines == nil {
		return
	}
	fmt.Fprintf(errw, "forma: what was approved for the folder that was at %s before is not taken up: this is another folder, "+
		"as a copy or a restored backup is.\n", dir)
	if lines != nil {
		fmt.Fprintln(errw, "To extract the projects that were chosen then:")
		for _, l := range lines {
			fmt.Fprintln(errw, l)
		}
	}
}
