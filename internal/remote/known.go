package remote

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// KnownKeys are the SHA256 fingerprints of the host keys ssh accepts for
// host, as Connect's ssh checks it: the known_hosts files and the name ssh
// -G resolves for host, read with ssh-keygen -F. A revoked key or a
// certificate authority is no host's key. Nil when none can be read.
func KnownKeys(ctx context.Context, host string) []string {
	if !ValidHost(host) {
		return nil
	}
	out, err := exec.CommandContext(ctx, "ssh", "-G", "--", host).Output() //nolint:gosec // the host checked by ValidHost
	if err != nil {
		return nil
	}
	name, files := knownLookup(string(out), os.Getenv("HOME"))
	var fps []string
	for _, f := range files {
		out, err := exec.CommandContext(ctx, "ssh-keygen", "-F", name, "-l", "-f", f).Output() //nolint:gosec // a name and files ssh -G gave
		if err != nil {
			continue // not found, or no such file
		}
		for _, fp := range foundKeys(string(out)) {
			if !slices.Contains(fps, fp) {
				fps = append(fps, fp)
			}
		}
	}
	return fps
}

// knownLookup reads ssh -G's config: the name a known_hosts line is under
// (HostKeyAlias, else HostName, with a port other than 22 in brackets),
// and the known_hosts files, user's first, ~ expanded with home.
func knownLookup(config, home string) (name string, files []string) {
	var hostname, alias, port string
	var user, global []string
	sc := bufio.NewScanner(strings.NewReader(config))
	for sc.Scan() {
		key, val, _ := strings.Cut(sc.Text(), " ")
		switch key {
		case "hostname":
			hostname = val
		case "hostkeyalias":
			alias = val
		case "port":
			port = val
		case "userknownhostsfile":
			user = strings.Fields(val)
		case "globalknownhostsfile":
			global = strings.Fields(val)
		}
	}
	name = hostname
	if alias != "" && alias != "none" {
		name = alias
	}
	if port != "" && port != "22" {
		name = "[" + name + "]:" + port
	}
	for _, f := range append(user, global...) {
		if rest, ok := strings.CutPrefix(f, "~/"); ok {
			f = filepath.Join(home, rest)
		}
		if f != "none" && filepath.IsAbs(f) {
			files = append(files, f)
		}
	}
	return name, files
}

// foundKeys are the fingerprints ssh-keygen -F -l prints, but of a line
// it marks (REVOKED, CA).
func foundKeys(out string) []string {
	var fps []string
	marked := false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if found, ok := strings.CutPrefix(line, "# Host "); ok {
			_, mark, _ := strings.Cut(found, " found: line ")
			marked = strings.Contains(strings.TrimSpace(mark), " ")
			continue
		}
		f := strings.Fields(line)
		if marked || len(f) < 3 || !strings.HasPrefix(f[2], "SHA256:") {
			continue
		}
		fps = append(fps, f[2])
	}
	return fps
}
