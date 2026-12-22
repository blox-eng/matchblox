package accounts

const trustKey = "hasTrustDialogAccepted"

// ShareTrust makes a Claude Code account trust the folders the default
// trusts, so a start on it does not ask again. It only adds trust, and
// changes no other key.
func ShareTrust(home, folder string) error {
	src, _, err := readObject(claudeConfig(home, ""))
	if err != nil {
		return err
	}
	from, err := src.in("projects")
	if err != nil {
		return err
	}
	var trusted []string
	for path := range from {
		p, err := from.in(path)
		if err != nil {
			return err
		}
		if string(p[trustKey]) == "true" {
			trusted = append(trusted, path)
		}
	}
	_, err = TrustFolders(home, folder, trusted...)
	return err
}

// Trusts tells if a Claude Code account ("" is the default) trusts root.
func Trusts(home, folder, root string) (bool, error) {
	o, _, err := readObject(claudeConfig(home, folder))
	if err != nil {
		return false, err
	}
	projects, err := o.in("projects")
	if err != nil {
		return false, err
	}
	p, err := projects.in(root)
	return string(p[trustKey]) == "true", err
}

const firstRunKey = "hasCompletedOnboarding"

// ShareFirstRun marks Claude Code's first run as done on an account when it
// is done on the default, so its first session opens on the prompt.
func ShareFirstRun(home, folder string) error {
	src, _, err := readObject(claudeConfig(home, ""))
	if err != nil || string(src[firstRunKey]) != "true" {
		return err
	}
	return changeObject(claudeConfig(home, folder), func(o object) (bool, error) {
		if string(o[firstRunKey]) == "true" {
			return false, nil
		}
		o[firstRunKey] = []byte("true")
		return true, nil
	})
}

// TrustFolders records that the builder trusts roots in a Claude Code
// account ("" is the default), as Yes on its trust question does, and gives
// those it added. A root is the key Claude Code reads: a repository's main
// checkout, or a folder in none.
func TrustFolders(home, folder string, roots ...string) (added []string, err error) {
	err = changeProjects(home, folder, func(to object) (bool, error) {
		added = nil
		for _, root := range roots {
			p, err := to.in(root)
			if err != nil {
				return false, err
			}
			if string(p[trustKey]) == "true" {
				continue
			}
			p[trustKey] = []byte("true")
			added = append(added, root)
			if err := to.set(root, p); err != nil {
				return false, err
			}
		}
		return len(added) > 0, nil
	})
	return added, err
}

// UntrustFolder takes back the trust of root that TrustFolders added.
func UntrustFolder(home, folder, root string) error {
	return changeProjects(home, folder, func(to object) (bool, error) {
		p, err := to.in(root)
		if err != nil || p[trustKey] == nil {
			return false, err
		}
		if delete(p, trustKey); len(p) == 0 {
			delete(to, root)
			return true, nil
		}
		return true, to.set(root, p)
	})
}

// changeProjects gives change what a Claude Code account keeps by folder.
func changeProjects(home, folder string, change func(object) (bool, error)) error {
	return changeObject(claudeConfig(home, folder), func(o object) (bool, error) {
		to, err := o.in("projects")
		if err != nil {
			return false, err
		}
		did, err := change(to)
		if err != nil || !did {
			return false, err
		}
		return true, o.set("projects", to)
	})
}
