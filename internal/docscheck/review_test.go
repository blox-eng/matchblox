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
	for _, k := range []string{"D", "c", "⏎", "y", "s", "v", "n", "p", "f"} {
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

// The review's first words name what waits at the default gate: a push
// that touches a sensitive path, not every change.
func TestReviewNamesItsScope(t *testing.T) {
	page, err := os.ReadFile("../../docs/review.md")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(page), "\n\n")
	opening, _, _ := strings.Cut(body, "\n\n")
	landing, err := os.ReadFile("../../www/index.html")
	if err != nil {
		t.Fatal(err)
	}
	var note string
	for l := range strings.SplitSeq(string(landing), "\n") {
		if strings.Contains(l, "for your read") {
			note = l
		}
	}
	for where, text := range map[string]string{"docs/review.md's opening": opening, "the landing's review line": note} {
		flat := strings.Join(strings.Fields(text), " ")
		for _, s := range []string{"CI", "sign-in", "secrets", "sensitive path"} {
			if !strings.Contains(flat, s) {
				t.Errorf("%s does not name %q: %q", where, s, flat)
			}
		}
	}
}
