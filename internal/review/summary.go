package review

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Summary is what the service tells consoles of one match's change: its
// size and why its push waits, never the diff's text. State is "waits",
// "pushed-unreviewed" when origin has a head that the gate would hold and
// that no one approved or let through, "cannot-read" with Note saying why,
// or "ready": a work branch pushed and not approved, which blocks nothing,
// with Note saying why when it cannot be read.
type Summary struct {
	Session string   `json:"session"`
	Pane    string   `json:"pane,omitempty"`   // the session's pane: two sessions may share a name
	Folder  string   `json:"folder,omitempty"` // of a review no session owns: its checkout's full path
	Dir     string   `json:"dir,omitempty"`    // the checkout the review reads: where the desk and the service read and act
	Repo    string   `json:"repo"`
	Branch  string   `json:"branch"`
	Head    string   `json:"head"`
	Base    string   `json:"base,omitempty"` // the commit the change is read from: base..head, as the judgment measured it
	URL     string   `json:"-"`              // the remote the judgment asked: an ok binds it
	Over    string   `json:"-"`              // what that remote had of the branch then
	Commits int      `json:"commits"`
	Files   int      `json:"files"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Why     []Reason `json:"why,omitempty"`
	State   string   `json:"state"`
	Note    string   `json:"note,omitempty"`
	Drops   int      `json:"drops,omitempty"` // the commits a rewrite takes off the remote
}

// NeedsOwner: a review in state needs the owner before anything else of
// its session, on the desk, on the phone and on the island.
func NeedsOwner(state string) bool {
	return state == "waits" || state == "pushed-unreviewed" || state == "cannot-read"
}

// SummaryOf sums up r, which waits for the reasons of v.
func SummaryOf(session, pane string, r Review, v Verdict, state string) Summary {
	sum := Summary{Session: session, Pane: pane, Repo: r.Repo, Branch: r.Branch, Head: r.Head, Base: r.Base,
		Commits: len(r.Commits), Files: len(r.Files), Why: v.Why, State: state, Drops: v.Drops}
	if sum.Commits == 0 && sum.Files == 0 && v.Waits { // only a rewrite: say what it drops
		sum.Note = "rewrites history"
		switch {
		case v.Drops == 1:
			sum.Note += " · drops 1 commit"
		case v.Drops > 1:
			sum.Note += fmt.Sprintf(" · drops %d commits", v.Drops)
		}
	}
	for _, f := range r.Files {
		sum.Added += f.Added
		sum.Removed += f.Removed
	}
	return sum
}

// Ready is a branch ready for review that the scan read: a line whose
// read failed only says so, and is no branch to review (#658).
func (s Summary) Ready() bool { return s.State == "ready" && s.Note == "" }

// Of tells whether the card is the session's in pane, named name: by its
// pane, or by name from an older service that names no pane.
func (s Summary) Of(pane, name string) bool {
	if s.Pane != "" {
		return s.Pane == pane
	}
	return name != "" && s.Session == name
}

// cardOrder is the order of a session's cards by state: what needs the
// owner first.
var cardOrder = []string{"pushed-unreviewed", "waits", "cannot-read", "ready"}

// CardRank is where a card in state goes among its session's cards, as
// CardOf takes them: lower first.
func CardRank(state string) int {
	if i := slices.Index(cardOrder, state); i >= 0 {
		return i
	}
	return len(cardOrder)
}

// CardOf is the card of the session in pane, named name, that needs the
// owner first: a head pushed without review, then one that waits, then
// one the scan cannot read, then a branch ready for review. The desk
// opens it and the service acts on it.
func CardOf(sums []Summary, pane, name string) (Summary, bool) {
	for _, state := range cardOrder {
		of := func(r Summary) bool { return r.Of(pane, name) && r.State == state }
		if i := slices.IndexFunc(sums, func(r Summary) bool { return of(r) && (state != "ready" || r.Ready()) }); i >= 0 {
			return sums[i], true // a ready branch the scan read before one it cannot read (#658)
		}
		if i := slices.IndexFunc(sums, of); i >= 0 {
			return sums[i], true
		}
	}
	return Summary{}, false
}

// CardAt is the card of the session in pane or by name at head, on
// branch when branch is not "": the card an act names. None: CardOf.
func CardAt(sums []Summary, pane, name, branch, head string) (Summary, bool) {
	i := slices.IndexFunc(sums, func(r Summary) bool {
		return head != "" && r.Of(pane, name) && r.Head == head && (branch == "" || r.Branch == branch)
	})
	if i < 0 {
		return CardOf(sums, pane, name)
	}
	return sums[i], true
}

// Card names the card: its session, pane, branch and head, as one line
// of plain text.
func (s Summary) Card() string {
	parts := []string{plain(s.Session)}
	if s.Session == "" {
		parts = []string{"no session · " + plain(s.Folder)}
	}
	if s.Pane != "" {
		parts = append(parts, "("+plain(s.Pane)+")")
	}
	for _, p := range []string{plain(s.Branch), plain(short(s.Head))} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " ")
}

// Line is the card and what it says: its state, why it waits and its
// note, as one line of plain text.
func (s Summary) Line() string {
	var says []string
	for _, w := range s.Why {
		says = append(says, plain(w.Label))
	}
	if s.Note != "" {
		says = append(says, plain(s.Note))
	}
	if len(says) == 0 {
		return s.Card() + " " + plain(s.State)
	}
	return s.Card() + " " + plain(s.State) + ": " + strings.Join(says, " · ")
}

// plain is s without control or format characters or bytes that are no
// UTF-8: no escape, new line or bidi mark of a branch name or a git error reaches a terminal or a log.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError { // RuneError: a byte that is no UTF-8, such as a raw C1
			return -1
		}
		return r
	}, s)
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

// StoresStamp changes when any store or the history of repo under root
// changes.
func StoresStamp(root, repo string) string {
	r, err := storeName(repo)
	if err != nil {
		return "-"
	}
	entries, err := os.ReadDir(filepath.Join(root, r))
	if errors.Is(err, fs.ErrNotExist) {
		return "" // as an empty folder: opening a store makes one
	}
	if err != nil {
		return "-"
	}
	stamp := ""
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != proposalsFile { // not .lock, .tmp-*, nor the answers to rules
			stamp += fmt.Sprintf("%s:%d:%d;", e.Name(), fi.ModTime().UnixNano(), fi.Size())
		}
	}
	return stamp
}
