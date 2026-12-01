package app

import (
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

func ruleProposal() review.Proposal {
	var cs []review.Comment
	for i, text := range []string{
		"Skipped with no word. Say which file and why.",
		"This fails silently — say which file failed and why.",
		"No message when the file is skipped: name the file and the reason.",
	} {
		cs = append(cs, review.Comment{File: "internal/sync/run.go", Line: 10 + i, Side: "new", Text: text})
	}
	return review.Proposal{ID: "p1a2", Repo: "acme/app", Rule: "Say which file and why.", Slug: "say-which-file-and-why", Session: "ux-pass", Comments: cs}
}

// proposalConsole is the desk with ux-pass at rest and the rule proposed
// on its host.
func proposalConsole(t *testing.T) Model {
	t.Helper()
	s := boardMatch("ux-pass", time.Hour)
	st := boardState(s)
	st.Proposals = []review.Proposal{ruleProposal()}
	m, _ := sideConsole(t, st)
	m.toList()
	return pressOn(m, "up") // the card leads the list: a new one does not take the choice
}

func TestProposalCardInNeedsYou(t *testing.T) {
	m := proposalConsole(t)
	lines, _, _ := m.sideList(80, 40)
	text := strings.Join(plainLines(lines), "\n")
	for _, want := range []string{
		"NEEDS YOU · 1",
		"a rule is ready · from 3 of your reviews",
		"Say which file and why.",
		"Skipped with no word. Say which file and why.",
		"This fails silently",
		"No message when the file is skipped",
		"1 AGENTS.md line  2 a guard  3 a gate trigger",
		"y starts it on rule/say-which-file-and-why · n drops it",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the list does not read %q:\n%s", want, text)
		}
	}
	if n := m.needCount(); n != 1 {
		t.Errorf("needCount = %d, want 1", n)
	}
	if !m.chosenSide().proposes() {
		t.Fatalf("the list chooses %v first, want the proposal", m.chosenSide())
	}
}

// TestYesStartsAMatch (desk): 1 2 3 pick the place, y sends the owner's
// yes with it, n the no; nothing else goes.
func TestYesStartsAMatchFromTheDesk(t *testing.T) {
	m := proposalConsole(t)
	m = pressOn(m, "3", "2")
	if acts := boardFake(m).acts(); len(acts) != 0 {
		t.Fatalf("a place key sent %+v", acts)
	}
	lines, _, _ := m.sideList(80, 40)
	if !strings.Contains(strings.Join(plainLines(lines), "\n"), "2 a guard") {
		t.Fatal("the picked place is not drawn")
	}
	m = pressOn(m, "y")
	acts := boardFake(m).acts()
	if len(acts) != 1 || acts[0].RecID != proto.ProposalYesPrefix+"p1a2" || acts[0].Text != "2" {
		t.Fatalf("y sent %+v, want proposal-yes:p1a2 with place 2", acts)
	}
	m = proposalConsole(t)
	m = pressOn(m, "n")
	acts = boardFake(m).acts()
	if len(acts) != 1 || acts[0].RecID != proto.ProposalNoPrefix+"p1a2" {
		t.Fatalf("n sent %+v, want proposal-no:p1a2", acts)
	}
}
