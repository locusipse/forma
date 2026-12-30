package folder

// What build files state. Each is parsed here and none is run, so a value
// that a build computes is not seen.

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// The ecosystems a package name belongs to.
const (
	ecoGo     = "go"
	ecoNpm    = "npm"
	ecoCargo  = "cargo"
	ecoPython = "python"
	ecoCMake  = "cmake"
	ecoZig    = "zig"
)

// A ref is one thing a build file says it needs: a folder, a Git repository or
// a package by name. Where more than one is set, the folder says which is
// meant, then the URL, then the name: the name is kept beside an address that
// need not be a repository's.
type ref struct {
	eco  string
	name string
	path string // relative to the repository's root
	url  string
	file string
}

// stated is what the build files of one repository state.
type stated struct {
	names []ref // the packages it is: eco and name
	needs []ref
}

// isManifest reports whether the file is one that is parsed.
func isManifest(file string) bool {
	switch path.Base(file) {
	case "go.mod", "go.work", "package.json", "Cargo.toml", "pyproject.toml", "CMakeLists.txt", "build.zig.zon":
		return true
	case ".gitmodules":
		return file == ".gitmodules"
	}
	return path.Ext(file) == ".cmake"
}

// parse adds what the file states to s, and reports whether the file could be
// parsed.
func (s *stated) parse(file string, content []byte) (parsed bool) {
	parsed = true
	content = bytes.TrimPrefix(content, []byte("\ufeff"))
	text := strings.ToValidUTF8(string(content), "?")
	dir := path.Dir(file)
	need := func(r ref) {
		r.file = file
		if path.IsAbs(r.path) {
			r.url, r.path = r.path, "" // a folder of this machine
		} else if r.path != "" {
			if r.path = path.Join(dir, r.path); r.path == "." {
				return
			}
		}
		s.needs = append(s.needs, r)
	}
	is := func(eco, name string) {
		if name != "" {
			s.names = append(s.names, ref{eco: eco, name: name, file: file})
		}
	}
	switch base := path.Base(file); {
	case base == "go.mod" || base == "go.work":
		goFile(text, is, need)
	case base == "package.json":
		parsed = json.Valid(content)
		npmFile(content, is, need)
	case base == "Cargo.toml":
		parsed = cargoFile(text, is, need)
	case base == "pyproject.toml":
		parsed = pythonFile(text, is, need)
	case base == ".gitmodules":
		for _, m := range submoduleURL.FindAllStringSubmatch(text, -1) {
			need(ref{url: strings.Trim(m[1], `"`)})
		}
	case base == "build.zig.zon":
		zigFile(text, is, need)
	default:
		// The way from the file's folder to the repository's root.
		root := "."
		if dir != "." {
			root += strings.Repeat("/..", strings.Count(dir, "/")+1)
		}
		cmakeFile(text, root, base == "CMakeLists.txt", is, need)
	}
	return parsed
}

type adds = func(eco, name string)

var submoduleURL = regexp.MustCompile(`(?m)^\s*url\s*=\s*(.+?)\s*$`)

func goFile(text string, is adds, need func(ref)) {
	block := ""
	var required []string
	replaced := map[string]ref{}
	for _, line := range strings.Split(text, "\n") {
		line, comment, _ := strings.Cut(line, "//")
		f := strings.Fields(strings.ReplaceAll(line, `"`, ""))
		if len(f) == 0 {
			continue
		}
		verb := block
		switch {
		case block != "" && f[0] == ")":
			block = ""
			continue
		case block == "" && len(f) == 2 && f[1] == "(":
			block = f[0]
			continue
		case block == "" && len(f) == 1 && strings.HasSuffix(f[0], "("):
			block = strings.TrimSuffix(f[0], "(")
			continue
		case block == "":
			verb, f = f[0], f[1:]
		}
		if len(f) == 0 {
			continue
		}
		switch verb {
		case "module":
			is(ecoGo, f[0])
		case "require":
			if strings.TrimSpace(comment) != "indirect" {
				required = append(required, f[0])
			}
		case "use":
			need(ref{eco: ecoGo, path: f[0]})
		case "replace":
			arrow := -1
			for i, w := range f {
				if w == "=>" {
					arrow = i
				}
			}
			if arrow < 1 || arrow+1 >= len(f) {
				continue
			}
			to := f[arrow+1]
			if to == "." || to == ".." || strings.HasPrefix(to, "./") || strings.HasPrefix(to, "../") {
				replaced[f[0]] = ref{eco: ecoGo, path: to}
			} else if !strings.HasPrefix(to, "/") {
				replaced[f[0]] = ref{eco: ecoGo, name: to}
			} else {
				replaced[f[0]] = ref{eco: ecoGo, url: to}
			}
		}
	}
	for _, m := range required {
		if r, ok := replaced[m]; ok {
			need(r)
			delete(replaced, m)
		} else {
			need(ref{eco: ecoGo, name: m})
		}
	}
	// A replacement in a work file needs no require line beside it.
	for _, r := range replaced {
		if r.path != "" || r.url != "" {
			need(r)
		}
	}
}

func npmFile(content []byte, is adds, need func(ref)) {
	var m struct {
		Name                 string          `json:"name"`
		Dependencies         map[string]any  `json:"dependencies"`
		DevDependencies      map[string]any  `json:"devDependencies"`
		PeerDependencies     map[string]any  `json:"peerDependencies"`
		OptionalDependencies map[string]any  `json:"optionalDependencies"`
		Resolutions          map[string]any  `json:"resolutions"`
		Workspaces           json.RawMessage `json:"workspaces"`
	}
	// One member of another type leaves the others read.
	_ = json.Unmarshal(content, &m)
	is(ecoNpm, m.Name)
	for i, deps := range []map[string]any{m.Dependencies, m.DevDependencies, m.PeerDependencies, m.OptionalDependencies, m.Resolutions} {
		resolution := i == 4
		for name, v := range deps {
			spec, _ := v.(string)
			r := ref{eco: ecoNpm, name: name}
			switch {
			case strings.HasPrefix(spec, "file:") || strings.HasPrefix(spec, "link:") || strings.HasPrefix(spec, "portal:"):
				_, r.path, _ = strings.Cut(spec, ":")
				r.name = ""
			case strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../"):
				r.path, r.name = spec, ""
			case strings.HasPrefix(spec, "git") || strings.HasPrefix(spec, "ssh:") ||
				strings.HasPrefix(spec, "https:") && strings.Contains(spec, ".git"):
				r.url = spec // the name tells when no remote can
			case strings.HasPrefix(spec, "npm:"):
				r.name = spec[4:]
				if at := strings.LastIndex(r.name, "@"); at > 0 {
					r.name = r.name[:at]
				}
			case strings.HasPrefix(spec, "https:") || strings.HasPrefix(spec, "http:"):
				r.url = spec
			case shorthand.MatchString(spec):
				r.url = "github:" + spec
			}
			// A resolution may name what is not needed directly: it says
			// something only with a folder or an address.
			if !resolution || r.path != "" || r.url != "" {
				if resolution {
					r.name = ""
				}
				need(r)
			}
		}
	}
	var list []string
	if json.Unmarshal(m.Workspaces, &list) != nil {
		var w struct {
			Packages []string `json:"packages"`
		}
		_ = json.Unmarshal(m.Workspaces, &w)
		list = w.Packages
	}
	for _, p := range list {
		p, _, _ = strings.Cut(p, "*")
		if p != "" {
			need(ref{eco: ecoNpm, path: p})
		}
	}
}

// shorthand is npm's "owner/repository" for a repository on GitHub.
var shorthand = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+(#.*)?$`)

var (
	tomlSection = regexp.MustCompile(`^\[\[?\s*([^\]]+?)\s*\]\]?$`)
	tomlString  = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
	inlinePath  = regexp.MustCompile(`(?:^|[{,])\s*path\s*=\s*["']([^"']+)["']`)
	inlineGit   = regexp.MustCompile(`(?:^|[{,])\s*git\s*=\s*["']([^"']+)["']`)
	inlinePkg   = regexp.MustCompile(`(?:^|[{,])\s*package\s*=\s*["']([^"']+)["']`)
)

// bare takes the comment off a line of TOML.
func bare(line string) string {
	quote := rune(0)
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#':
			return strings.TrimSpace(line[:i])
		}
	}
	return strings.TrimSpace(line)
}

// toml calls each with every key of the text: its section and its value,
// which for a list or a table of several lines is all of them joined. It
// reports false when one of those is never closed.
func toml(text string, each func(section, key, value string)) bool {
	section, key, end := "", "", ""
	var open []string // the lines of a value that is not closed yet
	for _, line := range strings.Split(text, "\n") {
		line = bare(line)
		if open != nil {
			if line != "" {
				open = append(open, line)
			}
			if strings.HasSuffix(line, end) {
				each(section, key, strings.Join(open, " "))
				open = nil
			}
			continue
		}
		if m := tomlSection.FindStringSubmatch(line); m != nil {
			section = strings.NewReplacer(`"`, "", `'`, "").Replace(m[1])
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.Trim(strings.TrimSpace(k), `"'`)
		v = strings.TrimSpace(v)
		if strings.HasPrefix(v, "[") && !strings.HasSuffix(v, "]") {
			open, end = []string{v}, "]"
			continue
		}
		if strings.HasPrefix(v, "{") && !strings.HasSuffix(v, "}") {
			open, end = []string{v}, "}"
			continue
		}
		each(section, key, v)
	}
	return open == nil
}

func unquoted(v string) string { return strings.Trim(strings.TrimSpace(v), `"'`) }

func strs(v string) []string {
	var out []string
	for _, m := range tomlString.FindAllStringSubmatch(v, -1) {
		out = append(out, m[1]+m[2])
	}
	return out
}

// table is the ref an entry of a dependency table states.
func table(eco, name, value string) ref {
	r := ref{eco: eco, name: name}
	if strings.HasPrefix(value, "{") {
		if m := inlinePkg.FindStringSubmatch(value); m != nil {
			r.name = m[1]
		}
		if m := inlinePath.FindStringSubmatch(value); m != nil {
			r.path, r.name = m[1], ""
		} else if m := inlineGit.FindStringSubmatch(value); m != nil {
			r.url, r.name = m[1], ""
		}
	}
	return r
}

// subtables gathers the keys of dependencies that have a section of their own.
type subtables struct {
	keys  map[string]string
	order []string
}

func (s *subtables) add(name, key, value string) {
	if s.keys == nil {
		s.keys = map[string]string{}
	}
	if _, ok := s.keys[name]; !ok {
		s.order = append(s.order, name)
	}
	s.keys[name] += "," + key + "=" + value
}

func (s *subtables) each(eco string, need func(ref)) {
	for _, name := range s.order {
		need(table(eco, name, "{"+s.keys[name]))
	}
}

func cargoFile(text string, is adds, need func(ref)) bool {
	var sections, patched subtables
	// A patch says where a dependency is only with a folder or a repository.
	located := func(r ref) {
		if r.path != "" || r.url != "" {
			need(r)
		}
	}
	closed := toml(text, func(section, key, value string) {
		parts := strings.Split(section, ".")
		last := parts[len(parts)-1]
		switch {
		case section == "package" && key == "name":
			is(ecoCargo, unquoted(value))
		case section == "workspace" && key == "members":
			for _, m := range strs(value) {
				m, _, _ = strings.Cut(m, "*")
				if m != "" {
					need(ref{eco: ecoCargo, path: m})
				}
			}
		case strings.HasSuffix(last, "dependencies"):
			name, rest, dotted := strings.Cut(key, ".")
			if dotted {
				value = "{" + rest + "=" + value + "}"
			}
			need(table(ecoCargo, name, value))
		case len(parts) > 1 && strings.HasSuffix(parts[len(parts)-2], "dependencies"):
			sections.add(last, key, value)
		case parts[0] == "patch" && strings.HasPrefix(value, "{"):
			located(table(ecoCargo, key, value))
		case parts[0] == "patch" && (key == "path" || key == "git"):
			patched.add(last, key, value)
		}
	})
	sections.each(ecoCargo, need)
	patched.each(ecoCargo, need)
	return closed
}

var requirement = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)`)

var pythonSeparators = regexp.MustCompile(`[-_.]+`)

// pythonName is a name of a Python package as the index compares it.
func pythonName(name string) string {
	return pythonSeparators.ReplaceAllString(strings.ToLower(name), "-")
}

func pythonFile(text string, is adds, need func(ref)) bool {
	required := func(line string) {
		m := requirement.FindStringSubmatch(line)
		if m == nil {
			return
		}
		r := ref{eco: ecoPython, name: pythonName(m[1])}
		if _, at, ok := strings.Cut(line, "@"); ok {
			at, _, _ = strings.Cut(strings.TrimSpace(at), ";")
			at = strings.TrimSpace(at)
			switch {
			case strings.HasPrefix(at, "git"):
				r.url, r.name = withoutRevision(at), ""
			case strings.HasPrefix(at, "file:"):
				r.url, r.name = at, ""
			case strings.HasPrefix(at, "https:") || strings.HasPrefix(at, "http:"):
				r.url = at
			case strings.HasPrefix(at, "."):
				r.path, r.name = at, ""
			}
		}
		need(r)
	}
	var sections subtables
	closed := toml(text, func(section, key, value string) {
		at := strings.LastIndex(section, ".")
		parent := section[:max(at, 0)]
		switch {
		case parent == "tool.uv.sources" || strings.HasPrefix(parent, "tool.poetry") && strings.HasSuffix(parent, "dependencies"):
			sections.add(pythonName(section[at+1:]), key, value)
		case (section == "project" || section == "tool.poetry") && key == "name":
			is(ecoPython, pythonName(unquoted(value)))
		case section == "project" && key == "dependencies" || section == "project.optional-dependencies" || section == "dependency-groups":
			for _, line := range strs(value) {
				required(line)
			}
		case strings.HasPrefix(section, "tool.poetry") && strings.HasSuffix(section, "dependencies") && key != "python",
			section == "tool.uv.sources":
			need(table(ecoPython, pythonName(key), value))
		}
	})
	sections.each(ecoPython, need)
	return closed
}

// withoutRevision takes the "@tag", "@branch" or "@commit" off the path of a
// Git URL. The "@" of "ssh://git@host" is before the path.
func withoutRevision(address string) string {
	address, _, _ = strings.Cut(address, "#")
	scheme, rest, ok := strings.Cut(address, "://")
	host, at, slash := strings.Cut(rest, "/")
	if !ok || !slash {
		return address
	}
	if i := strings.LastIndex(at, "@"); i >= 0 {
		at = at[:i]
	}
	return scheme + "://" + host + "/" + at
}

var (
	cmakeCall = regexp.MustCompile(`(?is)\b(project|find_package|add_subdirectory|fetchcontent_declare|externalproject_add)\s*\(([^)]*)\)`)
	cmakeNote = regexp.MustCompile(`(?m)#.*$`)
)

func cmakeFile(text, root string, lists bool, is adds, need func(ref)) {
	folders := strings.NewReplacer(`"`, "", "${CMAKE_CURRENT_SOURCE_DIR}", ".", "${CMAKE_CURRENT_LIST_DIR}", ".",
		"${CMAKE_SOURCE_DIR}", root, "${PROJECT_SOURCE_DIR}", root)
	for _, m := range cmakeCall.FindAllStringSubmatch(cmakeNote.ReplaceAllString(text, ""), -1) {
		args := strings.Fields(folders.Replace(m[2]))
		if len(args) == 0 {
			continue
		}
		switch strings.ToLower(m[1]) {
		case "project":
			if lists && !strings.Contains(args[0], "$") {
				is(ecoCMake, args[0])
			}
		case "find_package":
			if !strings.Contains(args[0], "$") {
				need(ref{eco: ecoCMake, name: args[0]})
			}
		case "add_subdirectory":
			if !strings.Contains(args[0], "$") {
				need(ref{eco: ecoCMake, path: args[0]})
			}
		default:
			for i := 1; i+1 < len(args); i++ {
				switch {
				case strings.Contains(args[i+1], "$"):
				case args[i] == "GIT_REPOSITORY" || args[i] == "URL":
					need(ref{eco: ecoCMake, url: args[i+1]})
				case args[i] == "SOURCE_DIR":
					need(ref{eco: ecoCMake, path: args[i+1]})
				}
			}
		}
	}
}

var (
	zigName = regexp.MustCompile(`(?m)^\s*\.name\s*=\s*(?:\.@?"?|")([A-Za-z0-9_-]+)`)
	zigDeps = regexp.MustCompile(`\.dependencies\s*=\s*\.\{`)
	zigDep  = regexp.MustCompile(`\.@?"?([A-Za-z0-9_-]+)"?\s*=\s*\.\{([^{}]*)\}`)
	zigPath = regexp.MustCompile(`\.path\s*=\s*"([^"]+)"`)
	zigURL  = regexp.MustCompile(`\.url\s*=\s*"([^"]+)"`)
)

func zigFile(text string, is adds, need func(ref)) {
	text = regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(text, "")
	if m := zigName.FindStringSubmatch(text); m != nil {
		is(ecoZig, m[1])
	}
	at := zigDeps.FindStringIndex(text)
	if at == nil {
		return
	}
	for _, m := range zigDep.FindAllStringSubmatch(text[at[1]:], -1) {
		r := ref{eco: ecoZig, name: m[1]}
		if p := zigPath.FindStringSubmatch(m[2]); p != nil {
			r.path, r.name = p[1], ""
		} else if u := zigURL.FindStringSubmatch(m[2]); u != nil {
			if r.url = u[1]; strings.HasPrefix(u[1], "git") {
				r.name = ""
			}
		}
		need(r)
	}
}

// scp is the short form git takes for ssh: [user@]host:path.
var scp = regexp.MustCompile(`^(?:[^@/:]+@)?([^/:]{2,}):([^/].*)$`)

// sshColon is an ssh URL with the path after a colon, as npm takes it:
// "ssh://git@host:owner/repository". Digits there are a port.
var sshColon = regexp.MustCompile(`^(ssh://(?:[^/@]*@)?[^/:@]+):([^/@]*[^0-9/@][^/@]*(?:/|$))`)

// remoteKey is what two forms of one remote share: the host and the path. It
// is "" for one that names no host.
func remoteKey(remote string) string {
	remote = strings.TrimPrefix(remote, "git+")
	remote, _, _ = strings.Cut(remote, "#")
	remote, _, _ = strings.Cut(remote, "?")
	remote = sshColon.ReplaceAllString(remote, "$1/$2")
	if rest, ok := strings.CutPrefix(remote, "github:"); ok {
		remote = "https://github.com/" + rest
	}
	var host, at string
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.Scheme == "file" {
			return ""
		}
		host, at = u.Hostname(), u.Path
	} else if m := scp.FindStringSubmatch(remote); m != nil {
		host, at = m[1], m[2]
	}
	at = strings.TrimSuffix(strings.Trim(at, "/"), ".git")
	if host == "" || at == "" {
		return ""
	}
	return strings.ToLower(host) + "/" + at
}
