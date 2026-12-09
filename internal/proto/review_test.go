package proto

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// A phone's review card names the session as its card does, with the
// counts and the why labels: no path, note or repository folder.
func TestPhoneReviewsNameNoPath(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{Name: "ux-pass", Pane: "%3", Number: 2, PID: 9, Start: 4, Cwd: "/srv/work/ux"}}
	doc.Reviews = []review.Summary{
		{Session: "ux-pass", Pane: "%3", Repo: "acme/app", Branch: "feat", Head: "3f9a2c1", Base: "0b1c2d3", Commits: 3, Files: 4, Added: 212, Removed: 38,
			Why: []review.Reason{{Label: "ci", Path: ".github/workflows/test.yml"}}, State: "waits", Note: "/srv/work/ux secret"},
		{Session: "gone", State: "waits"},
	}
	got := PhoneReviews(doc)
	want := PhoneReview{ID: sample.PhoneID(doc.Sessions[0]), Number: 2, Pane: "%3", Name: "ux-pass", Branch: "feat", Head: "3f9a2c1", Base: "0b1c2d3",
		State: "waits", Commits: 3, Files: 4, Added: 212, Removed: 38, Why: []string{"ci"}}
	if len(got) != 1 || !equalReview(got[0], want) {
		t.Fatalf("reviews %+v\nwant %+v", got, want)
	}
	b, _ := json.Marshal(got)
	for _, secret := range []string{".github", "/srv", "secret", "acme"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("the phone's review names %q: %s", secret, b)
		}
	}
}

func equalReview(a, b PhoneReview) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestHelloReadsReview(t *testing.T) {
	if (Hello{}).ReadsReview() || !(Hello{Reads: []string{"x", ReadReview}}).ReadsReview() {
		t.Fatal("ReadsReview reads the wrong field")
	}
}

// A card goes to the session in its pane, never to another of one name.
func TestPhoneReviewFollowsThePane(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{Name: "api-fix", Pane: "%2", PID: 2}, {Name: "api-fix", Pane: "%1", PID: 1}}
	doc.Reviews = []review.Summary{{Session: "api-fix", Pane: "%1", Head: "3f9a2c1", State: "waits"}}
	got := PhoneReviews(doc)
	if len(got) != 1 || got[0].Pane != "%1" || got[0].ID != sample.PhoneID(doc.Sessions[1]) {
		t.Fatalf("cards %+v, want one on %%1", got)
	}
	doc.Reviews[0].Session, doc.Reviews[0].Pane, doc.Reviews[0].Folder = "", "", "app" // no session's
	if got := PhoneReviews(doc); len(got) != 0 {
		t.Fatalf("cards %+v of a review no session owns, want none", got)
	}
}

// A phone's card of a rewrite with no file says how many commits it drops.
func TestPhoneReviewSaysWhatARewriteDrops(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{Name: "api-fix", Pane: "%1"}}
	doc.Reviews = []review.Summary{{Session: "api-fix", Pane: "%1", Head: "3f9a2c1", State: "waits", Drops: 2,
		Why: []review.Reason{{Label: "history"}}, Note: "rewrites history · drops 2 commits"}}
	got := PhoneReviews(doc)
	if len(got) != 1 || got[0].Drops != 2 || !slices.Equal(got[0].Why, []string{"history"}) {
		t.Fatalf("cards %+v, want one that drops 2 for history", got)
	}
	if b, _ := json.Marshal(got[0]); !strings.Contains(string(b), `"drops":2`) {
		t.Fatalf("the wire reads %s", b)
	}
}

// The owner's ruling, 2026-12-05: a work branch ready for review goes to
// the phone as a quiet card of its session, with what the desk's card
// counts, so Pocket opens its diff base..head. Its why stays empty.
func TestThePhoneGetsTheReadyCard(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{Name: "ux-pass", Pane: "%3", PID: 9, Number: 2}}
	doc.Reviews = []review.Summary{
		{Session: "ux-pass", Pane: "%3", Repo: "acme/app", Branch: "feat", Head: "3f9a2c1", Base: "0b1c2d3", Commits: 2, Files: 3, Added: 40, Removed: 7,
			State: "ready", Dir: "/srv/work/ux", URL: "/srv/origin.git"},
		{Folder: "/srv/other", Branch: "side", Head: "4e5f6a7", State: "ready"}, // no session's
		// #658: a branch the scan cannot read is no ready card on the phone
		{Session: "ux-pass", Pane: "%3", Branch: "stale", Head: "5a5a5a5", State: "ready", Note: "fetch first: this clone lacks 5a5a5a5"},
	}
	got := PhoneReviews(doc)
	want := PhoneReview{ID: sample.PhoneID(doc.Sessions[0]), Number: 2, Pane: "%3", Name: "ux-pass", Branch: "feat", Head: "3f9a2c1", Base: "0b1c2d3",
		State: "ready", Commits: 2, Files: 3, Added: 40, Removed: 7}
	if len(got) != 1 || !equalReview(got[0], want) {
		t.Fatalf("cards %+v\nwant %+v", got, want)
	}
	b, _ := json.Marshal(got)
	for _, secret := range []string{"/srv", "acme", "origin.git"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("the phone's ready card names %q: %s", secret, b)
		}
	}
}

// A session that runs outside tmux has no pane: its card reaches the
// phone by its name. A card no session owns never does.
func TestASessionOutsideTmuxGetsItsCardOnThePhone(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{Name: "bare", PID: 5, Number: 3}}
	doc.Reviews = []review.Summary{{Session: "bare", Head: "3f9a2c1", State: "waits"}, {Folder: "/work/app", Head: "4e5f6a7", State: "waits"}}
	got := PhoneReviews(doc)
	if len(got) != 1 || got[0].Name != "bare" || got[0].Head != "3f9a2c1" {
		t.Fatalf("cards %+v, want bare's alone", got)
	}
}

// A session's cards go in the order review.CardOf takes them, which a read
// that names no card opens: an older Pocket draws the first that waits or
// went out unreviewed, and opens that one.
func TestPhoneCardsGoInTheOrderAReadOpensThem(t *testing.T) {
	var doc state.Doc
	doc.Sessions = []sample.Session{{Name: "api-fix", Pane: "%1"}}
	doc.Reviews = []review.Summary{
		{Session: "api-fix", Pane: "%1", Branch: "feat", Head: "1111111", State: "ready"},
		{Session: "api-fix", Pane: "%1", Branch: "main", Head: "2222222", State: "waits"},
		{Session: "api-fix", Pane: "%1", Branch: "main", Head: "3333333", State: "pushed-unreviewed"},
	}
	want, _ := review.CardOf(doc.Reviews, "%1", "api-fix")
	got := PhoneReviews(doc)
	var heads []string
	for _, c := range got {
		heads = append(heads, c.Head)
	}
	if !slices.Equal(heads, []string{"3333333", "2222222", "1111111"}) || got[0].Head != want.Head {
		t.Fatalf("heads %v, want CardOf's %s first, then waits, then ready", heads, want.Head)
	}
}

// TestPhoneReviewsLeaveAHeldSessionOut: a held session shows only in HELD;
// its review reaches no phone until it is let go (owner, 2026-12-09).
func TestPhoneReviewsLeaveAHeldSessionOut(t *testing.T) {
	for _, by := range []string{"you", "stoker"} {
		var doc state.Doc
		doc.Sessions = []sample.Session{{Name: "ux-pass", Pane: "%3", SessionID: "ux", PID: 9, Start: 4}}
		doc.Reviews = []review.Summary{{Session: "ux-pass", Pane: "%3", Branch: "feat", Head: "3f9a2c1", State: "waits"}}
		doc.Holds = []holds.Hold{{SessionID: "ux", By: by}}
		if got := PhoneReviews(doc); len(got) != 0 {
			t.Errorf("held by %s: the phone gets %+v", by, got)
		}
	}
}
