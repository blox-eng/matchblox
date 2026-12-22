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
	return changeObject(claudeConfig(home, folder), func(o object) (bool, error) {
		to, err := o.in("projects")
		if err != nil {
			return false, err
		}
		did := false
		for _, path := range trusted {
			p, err := to.in(path)
			if err != nil {
				return false, err
			}
			if string(p[trustKey]) == "true" {
				continue
			}
			p[trustKey], did = []byte("true"), true
			if err := to.set(path, p); err != nil {
				return false, err
			}
		}
		if !did {
			return false, nil
		}
		return true, o.set("projects", to)
	})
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
