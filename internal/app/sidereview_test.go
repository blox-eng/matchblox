package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

func waitingReview(name string) review.Summary {
	return review.Summary{Session: name, Repo: "acme/app", Branch: "feature", Head: "3f9a2c1e5b",
		Commits: 3, Files: 4, Added: 212, Removed: 38,
		Why: []review.Reason{{Label: "ci", Path: ".github/workflows/test.yml"}}, State: "waits"}
}

// reviewModel is a console with ux-pass idle for a day (it finished) and
// the summary sum on its host.
func reviewModel(t *testing.T, sum review.Summary, edit func(*proto.State, sample.Session)) (Model, sample.Session) {
	t.Helper()
	s := boardMatch("ux-pass", time.Hour)
	s.Idle = 30 * time.Hour
	st := boardState(s)
	st.Reviews = []review.Summary{sum}
	if edit != nil {
		edit(&st, s)
	}
	m := boardModel(t, st)
	return m, m.all.sessions[0]
}

func TestReviewCardInNeedsYou(t *testing.T) {
	m, s := reviewModel(t, waitingReview("ux-pass"), nil)
	if h := m.sideStateOf(s); h != sideNeed {
		t.Fatalf("a waiting review is %v, want NEEDS YOU", h)
	}
	got := plainLines(m.sideRow(s, 80, false, sideLink{}))
	if len(got) != 3 || !strings.Contains(got[0], "ux-pass") ||
		!strings.Contains(got[1], "review waits · 3 commits · 4 files +212 −38") ||
		!strings.Contains(got[2], "why  ci .github/workflows/test.yml") {
		t.Fatalf("the card reads %q", got)
	}
	if n := m.needCount(); n != 1 {
		t.Errorf("needCount = %d, want 1", n)
	}
	if other, _ := reviewModel(t, waitingReview("someone-else"), nil); other.needCount() != 0 {
		t.Errorf("another match's review counts for ux-pass")
	}
}

func TestPushedWithoutReviewCard(t *testing.T) {
	sum := waitingReview("ux-pass")
	sum.State = "pushed-unreviewed"
	m, s := reviewModel(t, sum, nil)
	if h := m.sideStateOf(s); h != sideNeed {
		t.Fatalf("a push without review is %v, want NEEDS YOU", h)
	}
	got := plainLines(m.sideRow(s, 80, false, sideLink{}))
	if len(got) < 2 || !strings.Contains(got[1], "pushed without review · D review it now · head 3f9a2c1") {
		t.Fatalf("the card reads %q", got)
	}
	// A narrow list drops the head, never the way out.
	got = plainLines(m.sideRow(s, 40, false, sideLink{}))
	if len(got) < 2 || !strings.Contains(got[1], "pushed without review · D review") || strings.Contains(got[1], "…") {
		t.Fatalf("at 40 columns the card reads %q", got)
	}
}

// TestCannotReadCard: a review the scan cannot read is never silent.
func TestCannotReadCard(t *testing.T) {
	sum := review.Summary{Session: "ux-pass", State: "cannot-read", Note: "git log: bad object"}
	m, s := reviewModel(t, sum, nil)
	if h := m.sideStateOf(s); h != sideNeed {
		t.Fatalf("a review that cannot be read is %v, want NEEDS YOU", h)
	}
	got := plainLines(m.sideRow(s, 80, false, sideLink{}))
	if len(got) != 2 || !strings.Contains(got[1], "the review cannot read · git log: bad object") {
		t.Fatalf("the card reads %q", got)
	}
}

// TestReviewIsNotHeld: HELD is a park; a review that waits is never in it,
// whoever holds the match.
func TestReviewIsNotHeld(t *testing.T) {
	for _, by := range []string{holdByYou, "stoker"} {
		m, s := reviewModel(t, waitingReview("ux-pass"), func(st *proto.State, s sample.Session) {
			st.Holds = append(st.Holds, proto.Hold{SessionID: s.SessionID, Pane: s.Pane, Name: s.Name, By: by, Why: "not the priority"})
		})
		if h := m.sideStateOf(s); h != sideNeed {
			t.Errorf("held by %s: a waiting review is %v, want NEEDS YOU", by, h)
		}
		for _, l := range plainLines(m.sideRow(s, 80, true, sideLink{})) {
			if strings.Contains(strings.ToLower(l), "held") {
				t.Errorf("held by %s: a row says %q", by, l)
			}
		}
	}
}

func TestDeskReadsReviews(t *testing.T) {
	f := newFake()
	if msg := helloOn(f, "v1")(); msg != nil {
		t.Fatalf("hello: %v", msg)
	}
	if len(f.sent) != 1 || f.sent[0].Kind != proto.KindHello {
		t.Fatalf("sent %+v", f.sent)
	}
	var h proto.Hello
	if err := json.Unmarshal(f.sent[0].Body, &h); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.Reads, []string{"review"}) {
		t.Errorf("the desk's hello reads %q, want [review]", h.Reads)
	}
}

// TestReviewCardShowsEscapesAsText: a path, a label, a note or a head from
// git or the store draws its control characters as text, never as codes
// the owner's terminal runs.
func TestReviewCardShowsEscapesAsText(t *testing.T) {
	waits := waitingReview("ux-pass")
	waits.Why = []review.Reason{{Label: "ci\x1b[2J", Path: ".github/workflows/\x1b]52;c;aGk=\x07x.yml"}}
	pushed := waitingReview("ux-pass")
	pushed.State, pushed.Head = "pushed-unreviewed", "\x1b[31mab"
	broken := review.Summary{Session: "ux-pass", State: "cannot-read", Note: "bad \x1b[2Jobject"}
	for _, sum := range []review.Summary{waits, pushed, broken} {
		m, s := reviewModel(t, sum, nil)
		for _, l := range m.sideRow(s, 160, false, sideLink{}) {
			if strings.Contains(l, "\x1b]52") || strings.Contains(l, "\x1b[2J") || strings.Contains(l, "\x1b[31mab") || strings.ContainsRune(l, '\x07') {
				t.Errorf("%s: the card draws a raw escape: %q", sum.State, l)
			}
		}
	}
}

// TestHoldEnvUnarmedIsShown: a match whose hold could not arm says so on
// its row, chosen or not, with the reason drawn as text.
func TestHoldEnvUnarmedIsShown(t *testing.T) {
	m, s := reviewModel(t, review.Summary{}, func(st *proto.State, s sample.Session) {
		st.Unheld = map[string]string{s.Name: "hooks not written: \x1b[2Jread-only"}
	})
	for _, chosen := range []bool{false, true} {
		got := plainLines(m.sideRow(s, 120, chosen, sideLink{}))
		if len(got) < 2 || !strings.Contains(got[1], "push not held · hooks not written: ") {
			t.Fatalf("chosen %v: the row reads %q", chosen, got)
		}
		if strings.Contains(strings.Join(m.sideRow(s, 120, chosen, sideLink{}), ""), "\x1b[2J") {
			t.Fatalf("chosen %v: the reason draws a raw escape", chosen)
		}
	}
}

// Two matches share a name: the card is the one in its pane, not both.
func TestReviewCardFollowsThePane(t *testing.T) {
	sum := waitingReview("ux-pass")
	sum.Pane = "%99"
	m, s := reviewModel(t, sum, nil)
	if _, ok := m.reviewOf(s); ok {
		t.Fatalf("a review of pane %%99 shows on %s in %s", s.Name, s.Pane)
	}
	sum.Pane = s.Pane
	if m, s = reviewModel(t, sum, nil); m.sideStateOf(s) != sideNeed {
		t.Fatalf("a review of its own pane is not in NEEDS YOU")
	}
}

// A push that changes no file but rewrites history says what it drops,
// never a bare "0 commits · 0 files".
func TestReviewCardSaysWhatARewriteDrops(t *testing.T) {
	sum := review.Summary{Session: "ux-pass", Branch: "feature", Head: "3f9a2c1e5b", State: "waits", Drops: 2,
		Why: []review.Reason{{Label: "history"}}, Note: "rewrites history · drops 2 commits"}
	m, s := reviewModel(t, sum, nil)
	got := plainLines(m.sideRow(s, 80, false, sideLink{}))
	if len(got) != 3 || !strings.Contains(got[1], "review waits · rewrites history · drops 2 commits") ||
		strings.Contains(got[1], "0 files") || !strings.Contains(got[2], "why  history") {
		t.Fatalf("the card reads %q", got)
	}
}

// A review no session owns is a row of its own under its full path: it
// counts nowhere, so the group's head shows no count over it, and it
// names no key that cannot act on it.
func TestUnownedReviewIsANoSessionRow(t *testing.T) {
	sum := waitingReview("")
	sum.Folder = "/work/app"
	m, _ := reviewModel(t, sum, nil)
	if n := m.needCount(); n != 0 {
		t.Fatalf("needCount = %d, want 0", n)
	}
	text := strings.Join(plainLines(m.sidePanel(80, 40)), "\n")
	for _, want := range []string{"no session · /work/app", "review waits · 3 commits · 4 files +212 −38", "start a session in /work/app to review it"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the list has no %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "NEEDS YOU · 0") {
		t.Fatalf("the head counts 0 over a row:\n%s", text)
	}
	sum.State = "pushed-unreviewed"
	m, _ = reviewModel(t, sum, nil)
	text = strings.Join(plainLines(m.sidePanel(80, 40)), "\n")
	if !strings.Contains(text, "pushed without review · head 3f9a2c1") || strings.Contains(text, "D review") {
		t.Fatalf("the row names a key it has no use for:\n%s", text)
	}
}

// A work branch ready for review blocks nothing: its session stays where
// it works, counts in no NEEDS YOU, and its row says it is ready.
func TestAReadyCardIsNotNeedsYou(t *testing.T) {
	sum := waitingReview("ux-pass")
	sum.State, sum.Why = "ready", nil
	m, s := reviewModel(t, sum, nil)
	if h := m.sideStateOf(s); h == sideNeed {
		t.Fatal("a branch ready for review is in NEEDS YOU")
	}
	if n := m.needCount(); n != 0 {
		t.Errorf("needCount = %d, want 0", n)
	}
	got := plainLines(m.sideRow(s, 80, false, sideLink{}))
	if len(got) != 2 || !strings.Contains(got[1], "ready for review · 3 commits · 4 files +212 −38") {
		t.Fatalf("the row reads %q", got)
	}
}

// A work branch the scan cannot read is on the session's quiet line, with
// why, never in NEEDS YOU (the owner's ruling). It is not ready (#658).
func TestAnUnreadableReadyBranchIsAQuietLine(t *testing.T) {
	sum := waitingReview("ux-pass")
	sum.State, sum.Why, sum.Commits, sum.Files, sum.Note = "ready", nil, 0, 0, "fetch first: this clone lacks 5a5a5a5"
	m, s := reviewModel(t, sum, nil)
	if h := m.sideStateOf(s); h == sideNeed {
		t.Fatal("a work branch the review cannot read is in NEEDS YOU")
	}
	got := plainLines(m.sideRow(s, 100, false, sideLink{}))
	if len(got) != 2 || !strings.Contains(got[1], "the review cannot read · fetch first") || strings.Contains(got[1], "ready for review") {
		t.Fatalf("the row reads %q", got)
	}
}

// readyOf is a branch of ux-pass ready for review.
func readyOf(branch string) review.Summary {
	return review.Summary{Session: "ux-pass", Repo: "acme/app", Branch: branch, Head: "3f9a2c1e5b", Commits: 1, Files: 1, Added: 4, State: "ready"}
}

// The owner's ruling, 2026-12-04: branches ready for review are no
// NEEDS YOU rows. Three branches of one session are one quiet line on its
// row, and nothing counts in need you.
func TestThreeReadyBranchesAreOneQuietLine(t *testing.T) {
	m, s := reviewModel(t, readyOf("a"), func(st *proto.State, _ sample.Session) {
		unread := readyOf("d")
		unread.Note = "fetch first: this clone lacks 3f9a2c1" // #658: not ready, not counted
		st.Reviews = append(st.Reviews, readyOf("b"), readyOf("c"), unread)
	})
	if h := m.sideStateOf(s); h == sideNeed || m.needCount() != 0 {
		t.Fatalf("ready branches are in NEEDS YOU: %v, need %d", h.head(), m.needCount())
	}
	got := plainLines(m.sideRow(s, 80, false, sideLink{}))
	if len(got) != 2 || !strings.Contains(got[1], "3 branches ready for review") {
		t.Fatalf("the row reads %q", got)
	}
	if text := strings.Join(plainLines(m.sidePanel(80, 40)), "\n"); strings.Contains(text, "NEEDS YOU") {
		t.Fatalf("the list has a NEEDS YOU group:\n%s", text)
	}
}

// #658: a branch the scan cannot read never hides one it read. The
// session's row says the readable branch is ready, and ⏎ opens it.
func TestAnUnreadableBranchDoesNotHideTheReadyOne(t *testing.T) {
	unread := readyOf("d")
	unread.Note = "fetch first: this clone lacks 3f9a2c1"
	m, s := reviewModel(t, unread, func(st *proto.State, _ sample.Session) {
		st.Reviews = append(st.Reviews, readyOf("b"))
	})
	got := plainLines(m.sideRow(s, 100, false, sideLink{}))
	if len(got) != 2 || !strings.Contains(got[1], "ready for review · 1 commit") {
		t.Fatalf("the row reads %q, want branch b ready for review", got)
	}
	if r, _ := m.reviewOf(s); r.Branch != "b" {
		t.Fatalf("the card is %q, want b", r.Branch)
	}
}

// A change that reached the default branch without review is one NEEDS YOU
// row, counted.
func TestAnUnreviewedDefaultBranchIsOneNeedsYouRow(t *testing.T) {
	sum := waitingReview("ux-pass")
	sum.Branch, sum.State = "main", "pushed-unreviewed"
	m, s := reviewModel(t, sum, func(st *proto.State, _ sample.Session) {
		st.Reviews = append(st.Reviews, readyOf("a"), readyOf("b"))
	})
	if h := m.sideStateOf(s); h != sideNeed || m.needCount() != 1 {
		t.Fatalf("%v, need %d: want one NEEDS YOU row", h.head(), m.needCount())
	}
	text := strings.Join(plainLines(m.sidePanel(80, 40)), "\n")
	if strings.Count(text, "pushed without review") != 1 {
		t.Fatalf("the list:\n%s", text)
	}
}

// A push without review says what its note says: to fetch, or that
// GitHub is being asked.
func TestPushedWithoutReviewShowsItsNote(t *testing.T) {
	sum := waitingReview("ux-pass")
	sum.State, sum.Note = "pushed-unreviewed", "fetch to review: this clone lacks abc1234"
	m, s := reviewModel(t, sum, nil)
	got := plainLines(m.sideRow(s, 80, false, sideLink{}))
	if !slices.ContainsFunc(got, func(l string) bool { return strings.Contains(l, "fetch to review: this clone lacks abc1234") }) {
		t.Fatalf("the card reads %q, want its note", got)
	}
}
