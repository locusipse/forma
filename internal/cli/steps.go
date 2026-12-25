package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/locusipse/forma/internal/project"
)

// What the step commands of a workflow share: extract-step and build-step.
// Each step answers one JSON object on the standard output. A refusal is an
// answer, with "refused" and why, and exit code 0.

// A stepRefusal says why a step did nothing.
type stepRefusal struct {
	Refused string `json:"refused"`
	Why     string `json:"why"`
}

func writeAnswer(v any, out, errw io.Writer) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "%s\n", b)
	return ExitOK
}

// gitUsers reads the --git flag of a step: the JSON the run's input holds.
func gitUsers(given string) error {
	if given == "" {
		return nil
	}
	var users map[string]project.GitUser
	if err := json.Unmarshal([]byte(given), &users); err != nil {
		return fmt.Errorf("--git: %w", err)
	}
	project.GiveGitUsers(users)
	return nil
}

const gitUsage = "the person's git settings by folder, as JSON"

// stepProject finds the project a step is run on, in the home named or the
// default one.
func stepProject(home, ref string) (project.Home, project.Project, error) {
	if home != "" {
		// The run has Centurion's environment, not the person's.
		if err := os.Setenv(project.HomeVariable, home); err != nil {
			return project.Home{}, project.Project{}, err
		}
	}
	h, err := project.DefaultHome()
	if err != nil {
		return h, project.Project{}, err
	}
	p, err := h.Get(ref)
	return h, p, err
}
