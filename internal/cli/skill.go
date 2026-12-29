package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/locusipse/forma"
)

// forma skill show prints a file of one of the plugin's skills, as the program
// carries it: the workflows read the skill they follow this way, and need no
// checkout of Forma.

func runSkill(args []string, out, errw io.Writer) int {
	set := newFlags("skill", "show <skill> [file]", errw)
	asJSON := set.Bool("json", false, `write {"content", "sha256"} as JSON`)
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nWithout a file, the skill's SKILL.md. A file is one of the skill's folder, or references/<file>\nof the plugin, which the skills refer to.")
	}
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) < 2 || len(pos) > 3 || pos[0] != "show" {
		set.Usage()
		return ExitUsage
	}
	file := "SKILL.md"
	if len(pos) == 3 {
		file = pos[2]
	}
	content, err := skillFile(pos[1], file)
	if err != nil {
		return fail(errw, err)
	}
	if *asJSON {
		sum := sha256.Sum256(content)
		return writeAnswer(map[string]string{"content": string(content), "sha256": hex.EncodeToString(sum[:])}, out, errw)
	}
	if _, err := out.Write(content); err != nil {
		return fail(errw, err)
	}
	return ExitOK
}

// skillFile is a file of a skill, or a reference of the plugin.
func skillFile(skill, file string) ([]byte, error) {
	const plugin = "plugins/forma"
	none := fmt.Errorf("there is no file %s of the skill %s", file, skill)
	// A valid path has no "..", so nothing outside the two folders is named.
	if !fs.ValidPath(skill) || skill == "." || strings.Contains(skill, "/") || !fs.ValidPath(file) {
		return nil, none
	}
	if _, err := fs.Stat(forma.Plugin, path.Join(plugin, "skills", skill)); err != nil {
		return nil, fmt.Errorf("there is no skill %s", skill)
	}
	at := path.Join(plugin, "skills", skill, file)
	if strings.HasPrefix(file, "references/") {
		at = path.Join(plugin, file)
	}
	content, err := fs.ReadFile(forma.Plugin, at)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, none
	}
	return content, err
}
