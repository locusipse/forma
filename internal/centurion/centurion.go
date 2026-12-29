// Package centurion is Forma's client of Centurion: it finds the programs,
// asks them what they list, and reads and answers a run over the daemon's
// socket, by Centurion's run contract. It never opens Centurion's database.
package centurion

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Centurion is an installed Centurion, as this person's environment selects it.
type Centurion struct {
	Program  string // the centurion command
	Database string // the engine database, absolute; its socket is beside it
	Client   string // what the daemon is told the caller is
}

// ErrNotInstalled says that no centurion command was found.
var ErrNotInstalled = errors.New("no centurion program")

// Needed says which Centurion Forma's workflows need: their manifests are of
// the form that came after 0.4.0.
const Needed = "a Centurion newer than 0.4.0"

// ErrTooOld says that this Centurion lacks what Forma needs of it.
var ErrTooOld = errors.New("this Centurion is too old")

// ErrOldDaemon is ErrTooOld of a daemon that was started by an older
// Centurion than the program and still runs.
var ErrOldDaemon = fmt.Errorf("%w: its running daemon", ErrTooOld)

// home is Centurion's home: $CENTURION_HOME, else ~/.centurion.
func home() (string, error) {
	if dir := os.Getenv("CENTURION_HOME"); dir != "" {
		return filepath.Abs(dir)
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home directory: %w", err)
	}
	return filepath.Join(user, ".centurion"), nil
}

// ConfigFile is Centurion's config.toml, which lists its workflow folders.
// Forma never writes it.
func (c *Centurion) ConfigFile() string {
	dir, err := home()
	if err != nil {
		dir = "~/.centurion"
	}
	return filepath.Join(dir, "config.toml")
}

// Find looks for the centurion command: $CENTURION, else configured, the
// program the person has set or else the installed default, else on the PATH,
// else in Centurion's home, where its installer puts it.
func Find(client, configured string) (*Centurion, error) {
	dir, err := home()
	if err != nil {
		return nil, err
	}
	program := os.Getenv("CENTURION")
	if program == "" {
		program = configured
	}
	if program == "" {
		program = "centurion"
		if _, err := exec.LookPath(program); err != nil {
			program = filepath.Join(dir, "bin", "centurion")
		}
	}
	program, err = exec.LookPath(program)
	if err == nil {
		program, err = filepath.Abs(program)
	}
	if err != nil {
		return nil, ErrNotInstalled
	}
	database := os.Getenv("CENTURION_DATABASE")
	if database == "" {
		database = configuredDatabase(dir)
	}
	database, err = filepath.Abs(database)
	if err != nil {
		return nil, err
	}
	return &Centurion{Program: program, Database: database, Client: client}, nil
}

// configuredDatabase is [daemon] database of config.toml, which may be relative
// to the home, else the standard one. A file that cannot be read is reported by
// centurion itself.
func configuredDatabase(dir string) string {
	standard := filepath.Join(dir, "data", "centurion.db")
	file, err := os.Open(filepath.Join(dir, "config.toml"))
	if err != nil {
		return standard
	}
	defer file.Close()
	table := ""
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			table, _, _ = strings.Cut(line, "#")
			table = strings.TrimSpace(table)
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || table != "[daemon]" || strings.TrimSpace(key) != "database" {
			continue
		}
		quoted, err := strconv.QuotedPrefix(strings.TrimSpace(value))
		if err != nil {
			continue
		}
		if path, err := strconv.Unquote(quoted); err == nil && path != "" {
			if filepath.IsAbs(path) {
				return path
			}
			return filepath.Join(dir, path)
		}
	}
	return standard
}

// A commandError is a centurion command that failed.
type commandError struct {
	code int
	said string // the first line of its standard error
}

func (e *commandError) Error() string {
	if e.said == "" {
		return "centurion ended with exit " + strconv.Itoa(e.code)
	}
	return e.said
}

// command runs centurion on this database and returns its standard output.
func (c *Centurion) command(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Program, append([]string{"--database", c.Database, "--json"}, args...)...)
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		lines := strings.Split(strings.TrimSpace(said.String()), "\n")
		return nil, &commandError{exit.ExitCode(), strings.TrimPrefix(lines[len(lines)-1], "error: ")}
	case err != nil:
		return nil, fmt.Errorf("run %s: %w", c.Program, err)
	}
	return out.Bytes(), nil
}

// A Listing is what centurion workflow list says.
type Listing struct {
	Format  string `json:"format"`
	Folders []struct {
		Entry    string   `json:"entry"`
		Path     string   `json:"path"`
		Problems []string `json:"problems"`
	} `json:"folders"`
	Workflows []struct {
		Name     string   `json:"name"`
		Path     string   `json:"path"`
		Problems []string `json:"problems"`
	} `json:"workflows"`
}

// Workflows lists the workflow folders. A Centurion without them, or one that
// does not take the form of Forma's manifests, is ErrTooOld.
func (c *Centurion) Workflows(ctx context.Context) (Listing, error) {
	var listing Listing
	out, err := c.command(ctx, "workflow", "list")
	var failed *commandError
	if errors.As(err, &failed) && failed.code == 2 { // the command is not known
		return listing, ErrTooOld
	}
	if err != nil {
		return listing, err
	}
	if json.Unmarshal(out, &listing) != nil || listing.Format != "centurion.workflows.v1" {
		return listing, ErrTooOld
	}
	// The command that converts a manifest came with the form that Forma's are
	// in. A Centurion without it answers with the help of `workflow`, and
	// succeeds.
	out, err = c.command(ctx, "workflow", "convert", "--help")
	if errors.As(err, &failed) && failed.code == 2 || err == nil && !bytes.Contains(out, []byte("workflow convert")) {
		return listing, ErrTooOld
	}
	return listing, err
}

// GrantList reports ErrTooOld for a Centurion without the list of folders and
// programs a run may be granted. Grants filled from a run's input came with it.
func (c *Centurion) GrantList(ctx context.Context) error {
	out, err := c.command(ctx, "grant", "list", "--help")
	var failed *commandError
	if errors.As(err, &failed) && failed.code == 2 || err == nil && !bytes.Contains(out, []byte("grant list")) {
		return ErrTooOld
	}
	return err
}

// Install freezes workflows of the listed folders in Centurion's database, so
// that the daemon can start them. An installed version is left as it is.
func (c *Centurion) Install(ctx context.Context, names ...string) error {
	_, err := c.command(ctx, append([]string{"workflow", "install"}, names...)...)
	return err
}

// ClaudeCode reports whether the program that Centurion starts for a Claude
// turn can be found: $CENTURION_CLAUDE, else claude on the PATH.
func ClaudeCode() bool {
	program := os.Getenv("CENTURION_CLAUDE")
	if program == "" {
		program = "claude"
	}
	_, err := exec.LookPath(program)
	return err == nil
}
