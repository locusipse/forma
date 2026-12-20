package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// The installer owns browser launch and session reuse. Always serve with
// the same Forma executable, even if the user ran an absolute path.
func runExplorer(args []string, out, errw io.Writer) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "Usage: forma explorer [--no-open] [--port N] [project]\nOpen the local viewer using ctrn. Use forma serve for a foreground server.")
		return ExitOK
	}
	self, err := os.Executable()
	if err != nil {
		return fail(errw, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ctrn", append([]string{"forma", "explorer"}, args...)...)
	cmd.Env = append(os.Environ(), "CTRN_FORMA_BIN="+self)
	cmd.Stdout, cmd.Stderr = out, errw
	if err := cmd.Run(); err != nil {
		if code, ok := err.(*exec.ExitError); ok {
			return code.ExitCode()
		}
		return fail(errw, fmt.Errorf("could not run ctrn (use forma serve for manual startup): %w", err))
	}
	return ExitOK
}
