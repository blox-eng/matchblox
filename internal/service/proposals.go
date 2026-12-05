package service

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

// repoProposals is what the scan last read of one repository's rules.
type repoProposals struct {
	stamp string
	ps    []review.Proposal
}

// proposalFrom is a match a proposal may start from: its scan key (its
// checkout's folder), its name and its pane.
type proposalFrom struct{ key, name, pane string }

// proposalsOf are the open rule proposals of the repositories the matches
// in seen are in, each with the first match of its repository. A
// repository whose history and answers did not change is not read again.
func (s *Service) proposalsOf(matches []proposalFrom, seen map[string]reviewSeen) []review.Proposal {
	sc := &s.reviewScan
	cache := map[string]repoProposals{}
	var out []review.Proposal
	for _, m := range matches {
		repo := seen[m.key].repo
		if repo == "" {
			continue
		}
		if _, done := cache[repo]; done {
			continue
		}
		rp := sc.props[repo]
		if stamp := review.ProposalsStamp(s.reviewsRoot(), repo); stamp != rp.stamp || stamp == "-" {
			ps, err := review.Proposals(s.reviewsRoot(), repo)
			if err != nil {
				ps = nil // a history that cannot be read proposes nothing; the review says why
			}
			rp = repoProposals{stamp: stamp, ps: ps}
		}
		cache[repo] = rp
		for _, p := range rp.ps {
			p.Session, p.Pane, p.Dir = m.name, m.pane, m.key
			out = append(out, p)
		}
	}
	sc.props = cache
	return out
}

// proposalActOf is the proposal act recID names, and its proposal's id.
func proposalActOf(recID string) (id string, yes, ok bool) {
	if id, ok := strings.CutPrefix(recID, proto.ProposalYesPrefix); ok {
		return id, true, true
	}
	id, ok = strings.CutPrefix(recID, proto.ProposalNoPrefix)
	return id, false, ok
}

// proposalAct answers rule proposal id: a no keeps the dismissal and
// changes nothing else; a yes starts a match on branch rule/<slug> in the
// folder of a match of the repository, through today's new:session act,
// with a first message that names the rule, its three comments and the
// place picked, and keeps that the rule was taken once it started.
func (s *Service) proposalAct(ctx context.Context, a proto.Act, id string, yes bool) proto.Result {
	s.mu.Lock()
	i := slices.IndexFunc(s.cur.Proposals, func(p review.Proposal) bool { return p.ID == id })
	var p review.Proposal
	if i >= 0 {
		p = s.cur.Proposals[i]
	}
	s.mu.Unlock()
	if i < 0 {
		return proto.Result{Err: "that rule is not proposed any more"}
	}
	if !yes {
		if err := review.Dismiss(s.reviewsRoot(), p.Repo, id); err != nil {
			return proto.Result{Err: err.Error()}
		}
		s.dropProposal(id)
		return proto.Result{}
	}
	place := 1
	switch a.Text {
	case "", "1":
	case "2", "3":
		place = int(a.Text[0] - '0')
	default:
		return proto.Result{Err: "a rule goes in place 1, 2 or 3"}
	}
	x, ok := s.sessionAt(p.Pane)
	if p.Pane == "" {
		var err error
		x, err = s.sessionNamed(p.Session)
		ok = err == nil
	}
	if !ok || x.Cwd == "" {
		return proto.Result{Err: "no match of " + p.Repo + " runs here to start the rule from"}
	}
	agent := x.Agent
	if !slices.Contains(Startable, agent) {
		agent = "claude"
	}
	text, err := json.Marshal(proto.NewSession{Where: cmp.Or(p.Dir, x.Cwd), Branch: "rule/" + p.Slug, Agent: agent, First: rulePrompt(p, place)})
	if err != nil {
		return proto.Result{Err: err.Error()}
	}
	res := s.act(ctx, proto.Act{RecID: NewSessionID, Confirm: "y", Text: string(text), Console: true,
		From: a.From, FromKnown: a.FromKnown, FromPlaced: true, Brief: true})
	if res.Err != "" {
		return res
	}
	if err := review.Take(s.reviewsRoot(), p.Repo, id, place); err != nil {
		res.Note = "the rule's match started; the proposal stays: " + err.Error()
		return res
	}
	s.dropProposal(id)
	return res
}

func (s *Service) dropProposal(id string) {
	s.mu.Lock()
	s.cur.Proposals = slices.DeleteFunc(slices.Clone(s.cur.Proposals), func(p review.Proposal) bool { return p.ID == id })
	s.mu.Unlock()
	s.broadcast()
}

// rulePlaces are the words of the places a rule can live, by its key.
var rulePlaces = [...]string{1: "one line in AGENTS.md", 2: "a guard: a lint rule or a test that fails when it happens again",
	3: "a gate trigger: write up the [review] setting that makes a push wait on it, for me to add"}

// rulePrompt is the rule match's first message, one line: the rule and
// the place first, then the comments it comes from, each cut at 140
// characters, in proto.MaxBrief characters at most.
func rulePrompt(p review.Proposal, place int) string {
	text := fmt.Sprintf("Make this a rule of the repository: %q. Put it in place as %s. Change only that on this branch; I review it before it is pushed. It comes from %d of my review comments:",
		clipRunes(spaced(p.Rule), 120), rulePlaces[place], len(p.Comments))
	for i, c := range p.Comments {
		line := fmt.Sprintf(" %d. %q", i+1, clipRunes(spaced(c.Text), 140))
		if utf8.RuneCountInString(text+line) > proto.MaxBrief-20 {
			return text + fmt.Sprintf(" and %d more.", len(p.Comments)-i)
		}
		text += line
	}
	return text
}

// spaced is text with each run of white space as one space.
func spaced(text string) string { return strings.Join(strings.Fields(text), " ") }
