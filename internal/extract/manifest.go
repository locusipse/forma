package extract

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// The build files are read for what they state: a name, the names of what is
// depended on, and the files that are entry points. A file that cannot be
// read states nothing.

var (
	tomlSection = regexp.MustCompile(`^\[\[?\s*([^\]]+?)\s*\]\]?`)
	tomlKey     = regexp.MustCompile(`^"?([A-Za-z0-9_.-]+)"?\s*=\s*(.*)$`)
	quoted      = regexp.MustCompile(`["']([^"']+)["']`)
	required    = regexp.MustCompile(`^[A-Za-z0-9_.-]+`)
	zonName     = regexp.MustCompile(`(?m)^\s*\.name\s*=\s*(?:\.@?"?|")([A-Za-z0-9_-]+)`)
	zonDep      = regexp.MustCompile(`(?s)\.dependencies\s*=\s*\.\{(.*?)\n    \},`)
	zonDepName  = regexp.MustCompile(`(?m)^\s{8}\.@?"?([A-Za-z0-9_-]+)"?\s*=`)
	cmakeCall   = regexp.MustCompile(`(?i)\b(project|add_executable|add_library|target_link_libraries)\s*\(([^)]*)\)`)
)

func readManifest(file string, content []byte) (Package, []string) {
	dir := folderOf(file)
	p := Package{Dir: dir, Manifest: file}
	var entries []string
	text := strings.ToValidUTF8(string(content), "?")
	in := func(f string) string { return path.Join(dir, f) }
	switch path.Base(file) {
	case "go.mod":
		block := false
		for _, line := range strings.Split(text, "\n") {
			f := strings.Fields(line)
			switch {
			case len(f) == 0 || strings.HasSuffix(line, "// indirect"):
			case f[0] == "module" && len(f) > 1:
				p.Name = strings.Trim(f[1], `"`)
			case f[0] == "require" && len(f) > 1 && f[1] == "(":
				block = true
			case block && f[0] == ")":
				block = false
			case block:
				p.Depends = append(p.Depends, f[0])
			case f[0] == "require" && len(f) > 2:
				p.Depends = append(p.Depends, f[1])
			}
		}
	case "package.json":
		var m struct {
			Name             string         `json:"name"`
			Main             string         `json:"main"`
			Bin              any            `json:"bin"`
			Dependencies     map[string]any `json:"dependencies"`
			DevDependencies  map[string]any `json:"devDependencies"`
			PeerDependencies map[string]any `json:"peerDependencies"`
		}
		if json.Unmarshal(content, &m) != nil {
			break
		}
		p.Name = m.Name
		for _, deps := range []map[string]any{m.Dependencies, m.DevDependencies, m.PeerDependencies} {
			for name := range deps {
				p.Depends = append(p.Depends, name)
			}
		}
		if m.Main != "" {
			entries = append(entries, in(m.Main))
		}
		switch bin := m.Bin.(type) {
		case string:
			entries = append(entries, in(bin))
		case map[string]any:
			for _, v := range bin {
				if s, ok := v.(string); ok {
					entries = append(entries, in(s))
				}
			}
		}
	case "Cargo.toml", "pyproject.toml":
		section, list := "", false
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if list { // the dependencies of a Python project
				if strings.HasPrefix(line, "]") {
					list = false
				} else if m := quoted.FindStringSubmatch(line); m != nil {
					p.Depends = append(p.Depends, required.FindString(m[1]))
				}
				continue
			}
			if m := tomlSection.FindStringSubmatch(line); m != nil {
				section = m[1]
				continue
			}
			m := tomlKey.FindStringSubmatch(line)
			switch {
			case m == nil:
			case (section == "package" || section == "project") && m[1] == "name":
				p.Name = strings.Trim(m[2], `"' `)
			case strings.HasSuffix(section, "dependencies"):
				name, _, _ := strings.Cut(m[1], ".")
				p.Depends = append(p.Depends, name)
			case section == "project" && m[1] == "dependencies":
				for _, q := range quoted.FindAllStringSubmatch(m[2], -1) {
					p.Depends = append(p.Depends, required.FindString(q[1]))
				}
				list = !strings.Contains(m[2], "]")
			}
		}
	case "build.zig.zon":
		if m := zonName.FindStringSubmatch(text); m != nil {
			p.Name = m[1]
		}
		if m := zonDep.FindStringSubmatch(text); m != nil {
			for _, d := range zonDepName.FindAllStringSubmatch(m[1], -1) {
				p.Depends = append(p.Depends, d[1])
			}
		}
	case "CMakeLists.txt":
		for _, m := range cmakeCall.FindAllStringSubmatch(text, -1) {
			args := strings.Fields(m[2])
			if len(args) == 0 || strings.Contains(args[0], "$") {
				continue
			}
			switch strings.ToLower(m[1]) {
			case "project":
				p.Name = args[0]
			case "target_link_libraries":
				for _, a := range args[1:] {
					if a != "PUBLIC" && a != "PRIVATE" && a != "INTERFACE" && !strings.Contains(a, "$") {
						p.Depends = append(p.Depends, a)
					}
				}
			case "add_executable":
				for _, a := range args[1:] {
					entries = append(entries, in(a))
				}
			}
		}
	}
	sort.Strings(p.Depends)
	p.Depends = slices.Compact(p.Depends)
	return p, entries
}
