package accounts

import (
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
)

// signInsFile is where Claude Code keeps its sign-ins outside macOS, whose
// Keychain holds them.
func signInsFile(home, folder string) string {
	if folder == "" {
		folder = DefaultDir(home, "claude")
	}
	return filepath.Join(folder, ".credentials.json")
}

// copyServers adds the home's MCP servers to the Claude Code account in
// folder, and says how many. It never replaces a server that is there, and
// reads no sign-in.
func copyServers(home, folder string) (int, error) {
	src, _, err := readObject(claudeConfig(home, ""))
	if err != nil {
		return 0, err
	}
	n := 0
	err = changeObject(claudeConfig(home, folder), func(o object) (bool, error) {
		added, err := addServers(src, o)
		n = added
		return added > 0, err
	})
	return n, err
}

// CopySignIns adds the home's MCP sign-ins to the Claude Code account in
// folder, for the servers the account has, and says how many. It never
// replaces a sign-in that works, and reads no login into the account.
func CopySignIns(home, folder string) (int, error) {
	src, _, err := readObject(claudeConfig(home, ""))
	if err != nil {
		return 0, err
	}
	fromURLs, err := serverURLs(src)
	if err != nil {
		return 0, err
	}
	dst, _, err := readObject(claudeConfig(home, folder))
	if err != nil {
		return 0, err
	}
	urls, err := serverURLs(dst)
	if err != nil {
		return 0, err
	}
	signIns, _, err := readObject(signInsFile(home, ""))
	if err != nil {
		return 0, err
	}
	n := 0
	err = changeObject(signInsFile(home, folder), func(o object) (bool, error) {
		added, err := addSignIns(signIns, o, fromURLs, urls)
		n = added
		return added > 0, err
	})
	return n, err
}

// addServers adds to dst the servers of src it has none of: the builder's
// own, and those of each folder.
func addServers(src, dst object) (int, error) {
	n, err := addMissing(src, dst)
	if err != nil {
		return 0, err
	}
	from, err := src.in("projects")
	if err != nil {
		return 0, err
	}
	to, err := dst.in("projects")
	if err != nil {
		return 0, err
	}
	folders := 0
	for path := range from {
		a, errA := from.in(path)
		b, errB := to.in(path)
		if err := errors.Join(errA, errB); err != nil {
			return 0, err
		}
		added, err := addMissing(a, b)
		if err != nil {
			return 0, err
		}
		if added == 0 {
			continue
		}
		folders += added
		if err := to.set(path, b); err != nil {
			return 0, err
		}
	}
	if folders == 0 {
		return n, nil
	}
	return n + folders, dst.set("projects", to)
}

// addMissing adds to dst's mcpServers the ones of src it does not name.
func addMissing(src, dst object) (int, error) {
	from, errFrom := src.in("mcpServers")
	to, errTo := dst.in("mcpServers")
	if err := errors.Join(errFrom, errTo); err != nil {
		return 0, err
	}
	n := 0
	for name, server := range from {
		if _, there := to[name]; !there {
			to[name] = server
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, dst.set("mcpServers", to)
}

// serverURLs are the addresses each server name has in a config.
func serverURLs(cfg object) (map[string]map[string]bool, error) {
	urls := map[string]map[string]bool{}
	read := func(o object) error {
		servers, err := o.in("mcpServers")
		if err != nil {
			return err
		}
		for name, raw := range servers {
			var s struct {
				URL string `json:"url"`
			}
			if err := json.Unmarshal(raw, &s); err != nil {
				return err
			}
			if urls[name] == nil {
				urls[name] = map[string]bool{}
			}
			urls[name][s.URL] = true
		}
		return nil
	}
	if err := read(cfg); err != nil {
		return nil, err
	}
	folders, err := cfg.in("projects")
	if err != nil {
		return nil, err
	}
	for path := range folders {
		o, err := folders.in(path)
		if err != nil {
			return nil, err
		}
		if err := read(o); err != nil {
			return nil, err
		}
	}
	return urls, nil
}

// mcpSignIn is what a copy reads of a sign-in: whose it is, and whether it
// holds a token.
type mcpSignIn struct {
	Name    string `json:"serverName"`
	URL     string `json:"serverUrl"`
	Access  string `json:"accessToken"`
	Refresh string `json:"refreshToken"`
}

func (s mcpSignIn) works() bool { return s.Access != "" || s.Refresh != "" }

// addSignIns adds to dst the sign-ins of src that hold a token, where dst
// has none that does. urls are the servers of dst's account: a sign-in for
// a name it lacks stays out, and so does one for a name that has another
// address there, as that server is not the one the token is for. A sign-in
// that names no address is for the addresses its name has in src.
func addSignIns(src, dst object, fromURLs, urls map[string]map[string]bool) (int, error) {
	from, errFrom := src.in("mcpOAuth")
	to, errTo := dst.in("mcpOAuth")
	if err := errors.Join(errFrom, errTo); err != nil {
		return 0, err
	}
	n := 0
	for key, raw := range from {
		var have, there mcpSignIn
		if err := json.Unmarshal(raw, &have); err != nil {
			return 0, err
		}
		if old, ok := to[key]; ok {
			if err := json.Unmarshal(old, &there); err != nil {
				return 0, err
			}
		}
		if !have.works() || there.works() {
			continue
		}
		at := urls[have.Name]
		theirs := at[have.URL]
		if have.URL == "" {
			theirs = at != nil && maps.Equal(at, fromURLs[have.Name])
		}
		if !theirs {
			continue
		}
		to[key] = raw
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, dst.set("mcpOAuth", to)
}
