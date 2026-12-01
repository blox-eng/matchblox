package review

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/blox-eng/matchblox/internal/filelock"
)

// Proposal is a rule the owner's like comments ask for: three comments of
// one repository that share keywords. The owner sees it with its three
// comments and says y or n; nothing changes until a y. Session is a match
// in the repository, set by the service: a y starts the rule's match in
// its folder.
type Proposal struct {
	ID       string    `json:"id"`
	Repo     string    `json:"repo"`
	Rule     string    `json:"rule"`
	Slug     string    `json:"slug"`
	Comments []Comment `json:"comments"`
	Session  string    `json:"session,omitempty"`
}

// proposeAt is how many like comments make a proposal; joinAt is how many
// keywords a comment shares with a member of a cluster to join it.
const (
	proposeAt = 3
	joinAt    = 2
)

const proposalsFile = "proposals.json"

var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq("a an the and or but no not with which when what this that it is are was be to of in on for at by as so do does") {
		m[w] = true
	}
	return m
}()

// Keywords are the words of a comment that say what it is about, in the
// order they first come: lower case, no stop word, one of the endings ing,
// ed, ly or s cut where 2 letters or more stay, then a doubled last
// consonant made single (skipped, skipp, skip).
func Keywords(text string) []string {
	var out []string
	for w := range strings.FieldsFuncSeq(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if stopWords[w] {
			continue
		}
		for _, end := range []string{"ing", "ed", "ly", "s"} {
			if stem, ok := strings.CutSuffix(w, end); ok && len([]rune(stem)) >= 2 {
				w = stem
				break
			}
		}
		if r := []rune(w); len(r) >= 2 && r[len(r)-1] == r[len(r)-2] && consonant(r[len(r)-1]) {
			w = string(r[:len(r)-1])
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func consonant(r rune) bool {
	return unicode.IsLetter(r) && !strings.ContainsRune("aeiouy", r)
}

// shared are the keywords of a that b has too.
func shared(a, b []string) []string {
	var out []string
	for _, w := range a {
		if slices.Contains(b, w) {
			out = append(out, w)
		}
	}
	return out
}

// decided is the owner's answer to a proposal: "no", or "yes" with the
// place picked. Members are the keys of every comment of the cluster then:
// a cluster that holds one of them is not proposed again.
type decided struct {
	ID      string    `json:"id"`
	How     string    `json:"how"`
	Place   int       `json:"place,omitempty"`
	Members []string  `json:"members"`
	At      time.Time `json:"at"`
}

// Proposals are repo's open proposals under root: each cluster of 3 like
// comments or more from its sent reviews that the owner has not answered.
func Proposals(root, repo string) ([]Proposal, error) {
	r, err := storeName(repo)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, r)
	clusters, err := clustersIn(dir)
	if err != nil {
		return nil, err
	}
	answered, err := readDecided(dir)
	if err != nil {
		return nil, err
	}
	var out []Proposal
	for _, c := range clusters {
		if len(c) < proposeAt || slices.ContainsFunc(answered, func(d decided) bool { return slices.ContainsFunc(c, d.holds) }) {
			continue
		}
		out = append(out, proposalOf(repo, c))
	}
	return out, nil
}

// ProposalsStamp changes when what Proposals reads of repo changes: its
// history and the owner's answers. "-" when they cannot be read.
func ProposalsStamp(root, repo string) string {
	r, err := storeName(repo)
	if err != nil {
		return "-"
	}
	stamp := ""
	for _, name := range []string{"history.jsonl", proposalsFile} {
		fi, err := os.Stat(filepath.Join(root, r, name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			stamp += "none;"
		case err != nil:
			return "-"
		default:
			stamp += fmt.Sprintf("%d:%d;", fi.ModTime().UnixNano(), fi.Size())
		}
	}
	return stamp
}

func (d decided) holds(c Comment) bool { return slices.Contains(d.Members, commentKey(c)) }

// Dismiss keeps the owner's n on proposal id of repo: it is proposed no
// more. Nothing else changes.
func Dismiss(root, repo, id string) error { return decide(root, repo, id, "no", 0) }

// Take keeps the owner's y on proposal id of repo, with the place picked
// (1 an AGENTS.md line, 2 a guard, 3 a gate trigger): it is proposed no
// more.
func Take(root, repo, id string, place int) error {
	if place < 1 || place > 3 {
		return fmt.Errorf("review: place %d is not 1, 2 or 3", place)
	}
	return decide(root, repo, id, "yes", place)
}

func decide(root, repo, id, how string, place int) error {
	dir, err := repoDir(root, repo)
	if err != nil {
		return err
	}
	f, err := filelock.Lock(filepath.Join(dir, ".lock"))
	if err != nil {
		return err
	}
	if f != nil {
		defer f.Close() //nolint:errcheck // closing drops the lock
	}
	ps, err := Proposals(root, repo)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(ps, func(p Proposal) bool { return p.ID == id })
	if i < 0 {
		return errors.New("review: that rule is not proposed any more")
	}
	clusters, err := clustersIn(dir)
	if err != nil {
		return err
	}
	d := decided{ID: id, How: how, Place: place, At: time.Now().UTC()}
	for _, c := range clusters {
		if len(c) >= proposeAt && clusterID(c) == id {
			for _, m := range c {
				d.Members = append(d.Members, commentKey(m))
			}
		}
	}
	answered, err := readDecided(dir)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(append(answered, d), "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, proposalsFile))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

func readDecided(dir string) ([]decided, error) {
	b, err := os.ReadFile(filepath.Join(dir, proposalsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []decided
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("review: %s does not parse: %w", proposalsFile, err)
	}
	return out, nil
}

// clustersIn are the like comments of the sent reviews in dir's history,
// oldest first in each. A comment joins every cluster it shares joinAt
// keywords with a member of, and those clusters become one.
func clustersIn(dir string) ([][]Comment, error) {
	b, err := os.ReadFile(filepath.Join(dir, "history.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type member struct {
		c    Comment
		keys []string
		n    int // its place in the history
	}
	var clusters [][]member
	sent := 0
	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		var e Entry
		if json.Unmarshal(line, &e) != nil || e.Kind != "send" {
			continue
		}
		for _, c := range e.Comments {
			m := member{c, Keywords(c.Text), sent}
			sent++
			joined := []member{m}
			clusters = slices.DeleteFunc(clusters, func(cl []member) bool {
				if !slices.ContainsFunc(cl, func(o member) bool { return len(shared(m.keys, o.keys)) >= joinAt }) {
					return false
				}
				joined = append(cl, joined...)
				return true
			})
			slices.SortFunc(joined, func(a, b member) int { return a.n - b.n })
			clusters = append(clusters, joined)
		}
	}
	out := make([][]Comment, 0, len(clusters))
	for _, cl := range clusters {
		cs := make([]Comment, len(cl))
		for i, m := range cl {
			cs[i] = m.c
		}
		out = append(out, cs)
	}
	return out, nil
}

// proposalOf is the proposal of cluster c: its first three comments, and
// as the rule the sentence of them that holds the most keywords two
// comments share, the shortest of equals.
func proposalOf(repo string, c []Comment) Proposal {
	var keys [][]string
	for _, m := range c {
		keys = append(keys, Keywords(m.Text))
	}
	common := map[string]bool{}
	for i := range keys {
		for j := i + 1; j < len(keys); j++ {
			for _, w := range shared(keys[i], keys[j]) {
				common[w] = true
			}
		}
	}
	rule, best := "", -1
	for _, m := range c {
		for s := range strings.FieldsFuncSeq(m.Text, func(r rune) bool { return strings.ContainsRune(".!?;:—\n", r) }) {
			s = strings.TrimSpace(s)
			n := 0
			for _, w := range Keywords(s) {
				if common[w] {
					n++
				}
			}
			if n > best || n == best && len(s) < len(rule) {
				rule, best = s, n
			}
		}
	}
	if r := []rune(rule); len(r) > 0 {
		rule = string(unicode.ToUpper(r[0])) + string(r[1:]) + "."
	}
	return Proposal{ID: clusterID(c), Repo: repo, Rule: rule, Slug: slugOf(rule), Comments: slices.Clone(c[:proposeAt])}
}

// clusterID names a cluster by its first three comments: a later like
// comment does not change it.
func clusterID(c []Comment) string {
	h := sha256.New()
	for _, m := range c[:min(proposeAt, len(c))] {
		h.Write([]byte(commentKey(m) + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil)[:6])
}

func commentKey(c Comment) string {
	return fmt.Sprintf("%s\x1f%s\x1f%d\x1f%s\x1f%s", c.Head, c.File, c.Line, c.Side, c.Text)
}

// slugOf is rule as a branch name's last part: lower-case letters and
// digits joined by -, at most 40 characters.
func slugOf(rule string) string {
	words := strings.FieldsFunc(strings.ToLower(rule), func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	slug := ""
	for _, w := range words {
		if len(slug)+len(w)+1 > 40 {
			break
		}
		if slug != "" {
			slug += "-"
		}
		slug += w
	}
	if slug == "" {
		return "rule"
	}
	return slug
}
