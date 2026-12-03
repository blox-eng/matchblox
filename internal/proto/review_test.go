package proto

import (
	"encoding/json"
	"strings"
	"testing"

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
		{Session: "ux-pass", Repo: "acme/app", Branch: "feat", Head: "3f9a2c1", Commits: 3, Files: 4, Added: 212, Removed: 38,
			Why: []review.Reason{{Label: "ci", Path: ".github/workflows/test.yml"}}, State: "waits", Note: "/srv/work/ux secret"},
		{Session: "gone", State: "waits"},
	}
	got := PhoneReviews(doc)
	want := PhoneReview{ID: sample.PhoneID(doc.Sessions[0]), Number: 2, Pane: "%3", Name: "ux-pass", Branch: "feat", Head: "3f9a2c1",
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
	doc.Reviews[0].Pane = "" // an older service names no pane: by name
	if got := PhoneReviews(doc); len(got) != 1 {
		t.Fatalf("cards %+v from a service that names no pane, want one", got)
	}
}
