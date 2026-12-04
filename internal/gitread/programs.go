package gitread

import (
	"context"
	"errors"
	"strings"
)

// Programs is an error when the repository dir is in can make git, on a
// write the owner asks for there (a fast-forward, a worktree added or
// removed), run a program of its config or fetch from a place it names:
// a filter, an include the reader does not follow, a URL rewrite, a
// credential helper, a signature check, a merge or diff program, an ssh
// command or proxy, a transport it allows, a remote's own upload-pack or
// a submodule update. A write that fetches (fetch) also needs each
// remote's URL to be https or ssh: a local repository's upload-pack
// reads its own config. A partial clone is refused as for a read. The
// error names the setting's kind, never its value. Hooks and the file
// monitor are left to the caller's flags.
func Programs(ctx context.Context, dir string, fetch bool) error {
	r, err := open(ctx, dir)
	if err != nil {
		return err
	}
	for _, kv := range r.local {
		section, _, _ := strings.Cut(kv.key, ".")
		name := kv.key[strings.LastIndex(kv.key, ".")+1:]
		if why := programKey(section, name, kv.value, fetch); why != "" {
			return errors.New("gitread: the repository's config names " + why)
		}
	}
	return nil
}

func programKey(section, name, value string, fetch bool) string {
	switch section {
	case "filter", "include", "includeif", "url", "credential", "gpg", "merge", "protocol":
		return "a " + section + " setting"
	case "core":
		switch name {
		case "sshcommand", "gitproxy", "askpass", "editor", "pager":
			return "core." + name
		}
	case "diff":
		switch name {
		case "textconv", "command", "external":
			return "a diff program"
		}
	case "submodule", "fetch":
		switch name {
		case "update", "recurse", "recursesubmodules":
			return "a submodule update"
		}
	case "remote":
		switch name {
		case "uploadpack", "receivepack", "vcs", "promisor":
			return "a remote's " + name
		case "url", "pushurl":
			if fetch && !realTransport(value) {
				return "a remote that is no https or ssh URL"
			}
		}
	}
	return ""
}

// realTransport tells if url is https, ssh, or ssh's host:path form.
func realTransport(url string) bool {
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "ssh://") {
		return true
	}
	host, _, ok := strings.Cut(url, ":")
	return ok && host != "" && !strings.ContainsAny(host, "/\\") && !strings.Contains(url, "::") && !strings.Contains(url, "://")
}
