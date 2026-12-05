package review

import (
	"net/url"
	"slices"
	"strings"
	"time"
)

// Identity names the repository a remote URL reaches, the same only for
// spellings proven to reach one: a GitHub repository is its owner/name in
// lower case, by https, ssh:// or scp form, with or without ".git" (GitHub
// names ignore case). Any other URL is itself, with its host in lower case
// and no trailing "/": its user, its port and a ".git" may name another
// repository there. A local path is its exact string.
func Identity(raw string) string {
	u := strings.TrimSpace(raw)
	if repo, ok := githubIdentity(u); ok {
		return "github.com/" + repo
	}
	if strings.Contains(u, "://") {
		parsed, err := url.Parse(u)
		if err != nil || parsed.Scheme == "file" || parsed.Host == "" {
			return u
		}
		parsed.Host = strings.ToLower(parsed.Host)
		return strings.TrimRight(parsed.String(), "/")
	}
	if colon := strings.Index(u, ":"); colon > 0 && !strings.Contains(u[:colon], "/") {
		userHost := u[:colon]
		user, host, ok := strings.Cut(userHost, "@")
		if !ok {
			user, host = "", userHost
		} else {
			user += "@"
		}
		return user + strings.ToLower(host) + ":" + strings.TrimRight(u[colon+1:], "/")
	}
	return u
}

// GitHubRepo is the owner/name, in lower case, of a URL of a GitHub
// repository, as Identity reads it.
func GitHubRepo(u string) (string, bool) { return githubIdentity(strings.TrimSpace(u)) }

// githubIdentity is the owner/name, in lower case, of a URL of a GitHub
// repository: https://github.com/o/n, ssh://git@github.com[:22]/o/n,
// ssh://git@ssh.github.com:443/o/n or git@github.com:o/n, each with or
// without ".git" and a trailing "/".
func githubIdentity(u string) (string, bool) {
	p := ""
	if strings.Contains(u, "://") {
		parsed, err := url.Parse(u)
		if err != nil {
			return "", false
		}
		host, port := strings.ToLower(parsed.Hostname()), parsed.Port()
		switch {
		case parsed.Scheme == "https" && host == "github.com" && (port == "" || port == "443"):
		case parsed.Scheme == "ssh" && parsed.User.Username() == "git" && (host == "github.com" && (port == "" || port == "22") || host == "ssh.github.com" && port == "443"):
		default:
			return "", false
		}
		p = parsed.Path
	} else if rest, ok := strings.CutPrefix(u, "git@"); ok {
		host, path, ok := strings.Cut(rest, ":")
		if !ok || !strings.EqualFold(host, "github.com") {
			return "", false
		}
		p = path
	} else {
		return "", false
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(p, "/"), ".git"), "/")
	if len(parts) != 2 {
		return "", false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.Trim(strings.ToLower(part), "abcdefghijklmnopqrstuvwxyz0123456789-_.") != "" {
			return "", false
		}
	}
	return strings.ToLower(parts[0] + "/" + parts[1]), true
}

// knownKept is how long a remote a checkout named stays known after the
// checkout last named it.
const knownKept = 14 * 24 * time.Hour

// knownRemote is a remote URL a checkout's config named, by its common
// git folder: first, and last.
type knownRemote struct {
	Common string    `json:"common"`
	URL    string    `json:"url"`
	First  time.Time `json:"first"`
	Seen   time.Time `json:"seen"`
	// Answered: the service's own ask of URL had an answer once
	Answered bool   `json:"answered,omitempty"`
	MAC      string `json:"mac"`
}

const remotesRecord = "remotes.json"

func (r *Records) remotes() ([]knownRemote, error) {
	return readSigned(r, remotesRecord, func(k knownRemote) string { return k.MAC }, func(k knownRemote) knownRemote {
		k.MAC = ""
		k.MAC = r.mac(k)
		return k
	})
}

// SeeRemotes keeps that the checkout whose common git folder is common
// names urls now. A URL of a repository known under another spelling is
// kept under that one.
func (r *Records) SeeRemotes(common string, urls []string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.remotes()
	if err != nil {
		all = nil
	}
	changed := false
	for _, u := range urls {
		u = r.canonical(all, u)
		i := slices.IndexFunc(all, func(k knownRemote) bool { return k.Common == common && k.URL == u })
		switch {
		case i < 0:
			all = append(all, knownRemote{Common: common, URL: u, First: now.UTC(), Seen: now.UTC()})
		case now.Sub(all[i].Seen) > time.Hour:
			all[i].Seen = now.UTC()
		default:
			continue
		}
		changed = true
	}
	if !changed {
		return nil
	}
	all = slices.DeleteFunc(all, func(k knownRemote) bool { return now.Sub(k.Seen) > knownKept })
	for i := range all {
		all[i].MAC = ""
		all[i].MAC = r.mac(all[i])
	}
	return r.write(remotesRecord, all)
}

// MarkAnswered keeps that the remote at url answered the service's ask.
func (r *Records) MarkAnswered(url string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := r.remotes()
	if err != nil {
		all = nil
	}
	changed := false
	for i := range all {
		if all[i].URL == url && !all[i].Answered {
			all[i].Answered, changed = true, true
			all[i].MAC = ""
			all[i].MAC = r.mac(all[i])
		}
	}
	if !changed {
		return nil
	}
	return r.write(remotesRecord, all)
}

// Answered: the remote at url answered the service's ask once.
func (r *Records) Answered(url string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.remotes()
	return slices.ContainsFunc(all, func(k knownRemote) bool { return k.URL == url && k.Answered })
}

// KnownRemotes are the URLs the checkout of common named within
// knownKept, first named first.
func (r *Records) KnownRemotes(common string, now time.Time) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.remotes()
	var out []string
	for _, k := range all {
		if k.Common == common && now.Sub(k.Seen) <= knownKept && !slices.Contains(out, k.URL) {
			out = append(out, k.URL)
		}
	}
	return out
}

// Canonical is the URL the records keep the repository at u under: the
// first spelling of its Identity that a default or a checkout recorded,
// else u. Passes, defaults and dismissals of every spelling are one.
func (r *Records) Canonical(u string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	all, _ := r.remotes()
	return r.canonical(all, u)
}

func (r *Records) canonical(known []knownRemote, u string) string {
	id := Identity(u)
	defaults, _ := r.defaults()
	slices.SortStableFunc(defaults, func(a, b defaultRecord) int { return a.At.Compare(b.At) })
	for _, d := range defaults {
		if Identity(d.URL) == id {
			return d.URL
		}
	}
	known = slices.Clone(known)
	slices.SortStableFunc(known, func(a, b knownRemote) int { return a.First.Compare(b.First) })
	for _, k := range known {
		if Identity(k.URL) == id {
			return k.URL
		}
	}
	return u
}
