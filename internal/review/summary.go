package review

import (
	"fmt"
	"os"
)

// Summary is what the service tells consoles of one match's change: its
// size and why its push waits, never the diff's text. State is "waits", or
// "pushed-unreviewed" when origin has the head and no one approved it.
type Summary struct {
	Session string   `json:"session"`
	Repo    string   `json:"repo"`
	Branch  string   `json:"branch"`
	Head    string   `json:"head"`
	Commits int      `json:"commits"`
	Files   int      `json:"files"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Why     []Reason `json:"why,omitempty"`
	State   string   `json:"state"`
}

// SummaryOf sums up r, which waits for the reasons of v.
func SummaryOf(session string, r Review, v Verdict, state string) Summary {
	sum := Summary{Session: session, Repo: r.Repo, Branch: r.Branch, Head: r.Head,
		Commits: len(r.Commits), Files: len(r.Files), Why: v.Why, State: state}
	for _, f := range r.Files {
		sum.Added += f.Added
		sum.Removed += f.Removed
	}
	return sum
}

// Stamp changes when the store's record or history changes: a reader
// that keeps it reads the store again only then.
func (s *Store) Stamp() string {
	stamp := ""
	for _, name := range []string{s.file, s.historyFile()} {
		if fi, err := os.Stat(name); err == nil {
			stamp += fmt.Sprintf("%d:%d;", fi.ModTime().UnixNano(), fi.Size())
		} else {
			stamp += "-;"
		}
	}
	return stamp
}
