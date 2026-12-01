package docscheck

import (
	"os"
	"strings"
	"testing"
)

// The review has its keys on the keys page, and a page of its own that
// names the gate's setting, its four stops and each line the owner can
// meet: the hold's message, a push that went without review, and a review
// that cannot read.
func TestDocsNameReviewKeys(t *testing.T) {
	refs, err := Keys([]string{"../../docs/keys.md"})
	if err != nil {
		t.Fatal(err)
	}
	inReview := map[string]bool{}
	for _, r := range refs {
		if r.Table && strings.Contains(strings.ToLower(r.Section), "review") {
			inReview[r.Text] = true
		}
	}
	for _, k := range []string{"D", "c", "⏎", "y", "s", "v", "n", "p"} {
		if !inReview[k] {
			t.Errorf("docs/keys.md: no Key table under a review heading names %q", k)
		}
	}
	page, err := os.ReadFile("../../docs/review.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"[review]", "`off`", "`sensitive`", "`careful`", "`every`", "push waits:", "pushed without review", "cannot read"} {
		if !strings.Contains(string(page), s) {
			t.Errorf("docs/review.md does not name %s", s)
		}
	}
}
