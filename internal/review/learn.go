package review

import (
	"bytes"
	"context"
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
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/filelock"
)

// Proposal is a rule a model proposed from the owner's comments on one
// repository: three or more of them, from two sends or more. The owner
// sees it with its comments and says y or n; nothing changes until a y.
// Session is a match in the repository, set by the service: a y starts
// the rule's match in its folder.
type Proposal struct {
	ID       string    `json:"id"`
	Repo     string    `json:"repo"`
	Rule     string    `json:"rule"`
	Slug     string    `json:"slug"`
	Comments []Comment `json:"comments"`
	Session  string    `json:"session,omitempty"`
	Pane     string    `json:"pane,omitempty"` // Session's pane: two sessions may share a name
	Dir      string    `json:"-"`              // the checkout it came from, where its rule's match starts: never sent
}

// Kept is one sent comment as a Proposer reads it: the id it is cited
// by, its file and its words.
type Kept struct {
	ID   string `json:"id"`
	File string `json:"file"`
	Text string `json:"text"`
}

// Ask is what a Proposer reads: a repository's last sent comments, oldest
// first, and the rules already proposed or decided there.
type Ask struct {
	Comments []Kept   `json:"comments"`
	Rules    []string `json:"rules"`
}

// Proposed is one rule a Proposer proposes, and the comments it is from.
type Proposed struct {
	Rule       string   `json:"rule"`
	CommentIDs []string `json:"comment_ids"`
}

// Proposer reads a repository's comments and proposes a rule for each
// real repeat.
type Proposer interface {
	Propose(ctx context.Context, a Ask) ([]Proposed, error)
}

// ErrFewComments means a repository has fewer sent comments than a rule
// needs: nothing was asked.
var ErrFewComments = errors.New("review: fewer than 3 sent comments")

const (
	askComments = 30  // how many of the last sent comments a Proposer reads
	proposeAt   = 3   // how many comments a rule cites at the least
	maxRule     = 120 // the most characters a rule has
)

const proposalsFile = "proposals.json"

// rules is what proposals.json keeps: the open proposals and the owner's
// answers.
type rules struct {
	Open    []Proposal `json:"open,omitempty"`
	Decided []decided  `json:"decided,omitempty"`
}

// decided is the owner's answer to a proposal: "no", or "yes" with the
// place picked. Members are the keys of its comments: a proposal whose
// comments are all members is not kept again.
type decided struct {
	ID      string    `json:"id"`
	How     string    `json:"how"`
	Rule    string    `json:"rule"`
	Place   int       `json:"place,omitempty"`
	Members []string  `json:"members"`
	At      time.Time `json:"at"`
}

// sentComment is a comment of a sent review, with the send it went in.
type sentComment struct {
	Comment
	send int
}

// Learn asks p for rules from repo's last 30 sent comments under root and
// keeps each valid one as an open proposal. A proposal is valid when its
// rule is one sentence of 120 characters or fewer and it cites 3 comments
// or more, all known, from 2 sends or more, not all of them in one rule
// already decided or proposed. Dropped says why each other one was not
// kept.
func Learn(ctx context.Context, root, repo string, p Proposer) (dropped []string, err error) {
	dir, err := repoDir(root, repo)
	if err != nil {
		return nil, err
	}
	var sent []sentComment
	var had rules
	err = withLock(dir, func() error {
		if sent, err = lastSent(dir, askComments); err != nil {
			return err
		}
		had, err = readRules(dir)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(sent) < proposeAt {
		return nil, ErrFewComments
	}
	ask := Ask{Comments: make([]Kept, len(sent))}
	byID := make(map[string]int, len(sent))
	for i, c := range sent {
		id := fmt.Sprintf("c%d", i+1)
		ask.Comments[i] = Kept{ID: id, File: c.File, Text: c.Text}
		byID[id] = i
	}
	for _, o := range had.Open {
		ask.Rules = append(ask.Rules, o.Rule)
	}
	for _, d := range had.Decided {
		ask.Rules = append(ask.Rules, d.Rule)
	}
	proposed, err := p.Propose(ctx, ask)
	if err != nil {
		return nil, err
	}
	err = withLock(dir, func() error {
		now, err := readRules(dir)
		if err != nil {
			return err
		}
		added := false
		for _, pr := range proposed {
			prop, why := now.check(repo, pr, sent, byID)
			if why != "" {
				dropped = append(dropped, fmt.Sprintf("%q: %s", clip(pr.Rule, 60), why))
				continue
			}
			now.Open = append(now.Open, prop)
			added = true
		}
		if !added {
			return nil
		}
		return writeRules(dir, now)
	})
	return dropped, err
}

// check is pr as a proposal of repo, or why it is not one.
func (r rules) check(repo string, pr Proposed, sent []sentComment, byID map[string]int) (Proposal, string) {
	rule := strings.TrimSpace(pr.Rule)
	switch {
	case rule == "":
		return Proposal{}, "it has no rule"
	case utf8.RuneCountInString(rule) > maxRule:
		return Proposal{}, fmt.Sprintf("the rule is over %d characters", maxRule)
	case strings.IndexFunc(rule, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0:
		return Proposal{}, "the rule holds a control or format character"
	case !oneSentence(rule):
		return Proposal{}, "the rule is more than one sentence"
	}
	var at []int
	for _, id := range pr.CommentIDs {
		i, ok := byID[id]
		if !ok {
			return Proposal{}, fmt.Sprintf("it cites %q, which is no comment", clip(id, 20))
		}
		if !slices.Contains(at, i) {
			at = append(at, i)
		}
	}
	if len(at) < proposeAt {
		return Proposal{}, fmt.Sprintf("it cites fewer than %d comments", proposeAt)
	}
	slices.Sort(at)
	sends := map[int]bool{}
	cs := make([]Comment, len(at))
	keys := make([]string, len(at))
	for k, i := range at {
		sends[sent[i].send] = true
		cs[k] = sent[i].Comment
		keys[k] = commentKey(sent[i].Comment)
	}
	if len(sends) < 2 {
		return Proposal{}, "its comments are all from one review"
	}
	within := func(members []string) bool {
		return !slices.ContainsFunc(keys, func(k string) bool { return !slices.Contains(members, k) })
	}
	if slices.ContainsFunc(r.Decided, func(d decided) bool { return within(d.Members) }) {
		return Proposal{}, "its comments are a rule already decided"
	}
	if slices.ContainsFunc(r.Open, func(o Proposal) bool { return within(o.memberKeys()) }) {
		return Proposal{}, "its comments are a rule already proposed"
	}
	id := clusterID(keys)
	return Proposal{ID: id, Repo: repo, Rule: rule, Slug: slugOf(rule) + "-" + id[:4], Comments: cs}, ""
}

// oneSentence tells if rule is one sentence: no line break, and no ., !
// or ? followed by more words.
func oneSentence(rule string) bool {
	if strings.ContainsAny(rule, "\r\n") {
		return false
	}
	r := []rune(rule)
	for i := 0; i+1 < len(r); i++ {
		if strings.ContainsRune(".!?", r[i]) && unicode.IsSpace(r[i+1]) {
			return false
		}
	}
	return true
}

func (p Proposal) memberKeys() []string {
	keys := make([]string, len(p.Comments))
	for i, c := range p.Comments {
		keys[i] = commentKey(c)
	}
	return keys
}

// lastSent are the last n comments of the sent reviews in dir's history,
// oldest first, each with its send.
func lastSent(dir string, n int) ([]sentComment, error) {
	b, err := os.ReadFile(filepath.Join(dir, "history.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []sentComment
	send := 0
	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		var e Entry
		if json.Unmarshal(line, &e) != nil || e.Kind != "send" {
			continue
		}
		send++
		for _, c := range e.Comments {
			if strings.TrimSpace(c.Text) != "" {
				out = append(out, sentComment{c, send})
			}
		}
	}
	return out[max(0, len(out)-n):], nil
}

// Proposals are repo's open proposals under root.
func Proposals(root, repo string) ([]Proposal, error) {
	r, err := storeName(repo)
	if err != nil {
		return nil, err
	}
	kept, err := readRules(filepath.Join(root, r))
	if err != nil {
		return nil, err
	}
	return kept.Open, nil
}

// ProposalsStamp changes when what Proposals reads of repo changes. "-"
// when it cannot be read.
func ProposalsStamp(root, repo string) string {
	r, err := storeName(repo)
	if err != nil {
		return "-"
	}
	fi, err := os.Stat(filepath.Join(root, r, proposalsFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "none"
	case err != nil:
		return "-"
	}
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}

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
	return withLock(dir, func() error {
		kept, err := readRules(dir)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(kept.Open, func(p Proposal) bool { return p.ID == id })
		if i < 0 {
			return errors.New("review: that rule is not proposed any more")
		}
		p := kept.Open[i]
		kept.Open = slices.Delete(kept.Open, i, i+1)
		kept.Decided = append(kept.Decided, decided{ID: id, How: how, Rule: p.Rule, Place: place, Members: p.memberKeys(), At: time.Now().UTC()})
		return writeRules(dir, kept)
	})
}

func withLock(dir string, do func() error) error {
	f, err := filelock.Lock(filepath.Join(dir, ".lock"))
	if err != nil {
		return err
	}
	if f != nil {
		defer func() { _ = f.Close() }() // closing drops the lock
	}
	return do()
}

func readRules(dir string) (rules, error) {
	var out rules
	b, err := os.ReadFile(filepath.Join(dir, proposalsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, fmt.Errorf("review: %s does not parse: %w", proposalsFile, err)
	}
	return out, nil
}

func writeRules(dir string, r rules) error {
	b, err := json.MarshalIndent(r, "", "  ")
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

// clusterID names a proposal by the keys of its comments, in order.
func clusterID(keys []string) string {
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil)[:6])
}

func commentKey(c Comment) string {
	return fmt.Sprintf("%s\x1f%s\x1f%d\x1f%s\x1f%s", c.Head, c.File, c.Line, c.Side, c.Text)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// slugOf is rule as the start of a branch name's last part: lower-case
// ASCII letters and digits joined by -, at most 40 characters, "rule"
// when it has none. Learn adds the proposal's id, so two like rules get
// two branches.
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
