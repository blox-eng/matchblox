package review

import (
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Identity names the repository a remote URL reaches, the same for each
// spelling of it: no scheme or user, the host in lower case, ssh's
// host:path form as ssh://host/path, the default port dropped, and no
// trailing "/", "/." or ".git". On GitHub, whose names ignore case, the
// path is in lower case too, and ssh.github.com:443 is github.com.
func Identity(raw string) string {
	u := strings.TrimSpace(raw)
	host, p := "", u
	switch {
	case strings.Contains(u, "://"):
		parsed, err := url.Parse(u)
		if err != nil {
			return u
		}
		p = parsed.Path
		if parsed.Scheme != "file" {
			host = strings.ToLower(parsed.Hostname())
			defaultPort := parsed.Port() == "22" && parsed.Scheme == "ssh" || parsed.Port() == "443" && (parsed.Scheme == "https" || host == "ssh.github.com")
			if parsed.Port() != "" && !defaultPort {
				host += ":" + parsed.Port()
			}
		}
	default:
		if colon := strings.Index(u, ":"); colon > 0 && !strings.Contains(u[:colon], "/") {
			host, p = strings.ToLower(u[:colon]), u[colon+1:]
			if _, h, ok := strings.Cut(host, "@"); ok {
				host = h
			}
		}
	}
	if host == "ssh.github.com" {
		host = "github.com"
	}
	if host == "" {
		p = filepath.Clean(p)
	} else {
		p = strings.TrimPrefix(path.Clean("/"+p), "/")
	}
	p = strings.TrimSuffix(strings.TrimRight(p, "/"), ".git")
	if host == "github.com" {
		p = strings.ToLower(p)
	}
	if host == "" {
		return "file:" + p
	}
	return host + "/" + p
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
