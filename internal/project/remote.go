package project

import (
	"net/url"
	"strings"
)

// scpRemote splits the short form of an SSH remote, [user@]host:path.
func scpRemote(remote string) (host, path string, ok bool) {
	i := strings.IndexByte(remote, ':')
	if i < 0 || strings.Contains(remote[:i], "/") || strings.HasPrefix(remote[i+1:], ":") {
		return "", "", false // a local path, or a remote helper's transport::address
	}
	host, path = remote[:i], remote[i+1:]
	// user:password@host:path is no remote, and it holds a secret.
	if !strings.Contains(host, "@") && strings.Contains(path, "@") {
		return "", "", false
	}
	host = host[strings.LastIndexByte(host, '@')+1:]
	// A drive letter, or a file: URL without its slashes, is a local path.
	if len(host) < 2 || strings.EqualFold(host, "file") {
		return "", "", false
	}
	return host, path, true
}

// publicRemote is a remote as a manifest may hold it: "" for a path on this
// machine or anything that is not clearly a URL, and no secret in the rest.
func publicRemote(remote string) string {
	if strings.ContainsFunc(remote, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return ""
	}
	if !strings.Contains(remote, "://") {
		if _, _, ok := scpRemote(remote); ok {
			return remote
		}
		return ""
	}
	u, err := url.Parse(remote)
	if err != nil || u.Host == "" || u.Scheme == "file" || strings.Contains(u.Scheme, "::") {
		return ""
	}
	switch u.Scheme {
	case "ssh", "git+ssh", "ssh+git":
		if u.User != nil { // the user names the account; a password does not belong
			u.User = url.User(u.User.Username())
		}
	default:
		u.User = nil
		u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = "", false, "", ""
	}
	return u.String()
}

// remoteKey is what two forms of one remote share: the host and the path. It
// is "" for a remote that names no host.
func remoteKey(remote string) string {
	var host, path string
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.Scheme == "file" {
			return ""
		}
		host, path = u.Hostname(), u.Path
		if p := u.Port(); p != "" && p != "22" && p != "80" && p != "443" {
			host += ":" + p
		}
	} else {
		var ok bool
		if host, path, ok = scpRemote(remote); !ok {
			return ""
		}
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	path = strings.TrimRight(path, "/")
	if host == "" || path == "" {
		return ""
	}
	return strings.ToLower(host) + "/" + path
}
