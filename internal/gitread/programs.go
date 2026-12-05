package gitread

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// Programs is an error unless the repository dir is in is plain enough
// for a write the owner asks for there (a fast-forward, a worktree added
// or removed) to run git in it: every setting of its own config, and its
// worktree's, is one known to make git run nothing and read nowhere else,
// and its git folder is inside its common folder. A write that fetches
// (fetch) also needs each remote's URL to be https or ssh: a local
// repository's upload-pack reads its own config. The repository is opened
// as for a read, so a partial clone, alternates and a working tree set
// elsewhere are refused too. The error names the setting, never its value.
// Hooks and the file monitor are left to the caller's flags.
func Programs(ctx context.Context, dir string, fetch bool) error {
	r, err := open(ctx, dir)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(r.common, r.gitDir); err != nil || strings.HasPrefix(rel, "..") {
		return errors.New("gitread: the checkout's git folder is outside its repository")
	}
	for _, kv := range r.local {
		section, _, _ := strings.Cut(kv.key, ".")
		name := kv.key[strings.LastIndex(kv.key, ".")+1:]
		if !inert(section, name) {
			return errors.New("gitread: the repository's config sets " + section + "." + name + ", which this write does not take")
		}
		if fetch && section == "remote" && (name == "url" || name == "pushurl") && !realTransport(kv.value) {
			return errors.New("gitread: a remote of the repository is no https or ssh URL")
		}
	}
	return nil
}

// inert are the settings a clone, a branch and a worktree write that make
// git run no program and read nothing outside the repository. Anything
// else is refused, so a setting a newer git adds is refused too.
func inert(section, name string) bool {
	switch section {
	case "core":
		switch name {
		case "bare", "repositoryformatversion", "filemode", "ignorecase", "logallrefupdates", "precomposeunicode", "symlinks":
			return true
		case "worktree": // open took it only when it is the checkout itself, as a submodule's is
			return true
		}
	case "remote":
		return name == "url" || name == "pushurl" || name == "fetch"
	case "branch":
		return name == "remote" || name == "merge"
	case "user":
		return name == "name" || name == "email"
	case "extensions":
		return name == "worktreeconfig"
	}
	return false
}

// realTransport tells if url is https, ssh, or ssh's host:path form.
func realTransport(url string) bool {
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "ssh://") {
		return true
	}
	host, _, ok := strings.Cut(url, ":")
	return ok && host != "" && !strings.ContainsAny(host, "/\\") && !strings.Contains(url, "::") && !strings.Contains(url, "://")
}
