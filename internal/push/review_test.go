package push

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/holds"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// reviewDoc is ux-pass, idle, whose push waits at head: its diff, its
// note and its paths hold a secret.
func reviewDoc(head, st string) state.Doc {
	x := sess("ux", false, t0)
	x.Name = "ux-pass"
	d := doc([]sample.Session{x}, nil)
	d.Reviews = []review.Summary{{
		Session: "ux-pass", Repo: "acme/AWS_SECRET=abc", Branch: "feat", Head: head,
		Commits: 3, Files: 4, Added: 212, Removed: 38,
		Why:   []review.Reason{{Label: "ci", Path: ".github/workflows/test.yml"}, {Label: "secrets", Path: "config/AWS_SECRET=abc.env"}},
		State: st, Note: "AWS_SECRET=abc in config/prod.env line 12",
	}}
	return d
}

func reviewPhone(t *testing.T, name string) (Registration, []byte) {
	t.Helper()
	p, k := phone(t, name, true, false)
	p.Reads = []string{"review"}
	return p, k.Bytes()
}

// Hostile: the buzz of a waiting review carries the session's number and
// phone id, the counts and the why labels, sealed; no path, code line,
// note, head or repository, in clear or sealed.
func TestReviewBuzzHasNoCode(t *testing.T) {
	r := &fakeRelay{}
	p, key := reviewPhone(t, "a")
	s := newSender(t, r, &clock{t: t0}, p)
	s.handle(reviewDoc("3f9a2c1e", "waits"))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v, want one", ev)
	}
	var body buzzBody
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	// The sealed part is random letters: one run in many it spells "abc".
	open := strings.Replace(string(ev[0].Payload), base64.StdEncoding.EncodeToString(body.Buzz.Sealed), "", 1)
	for _, secret := range []string{"AWS_SECRET", "abc", ".github", "config/", "3f9a2c1e", "acme", "ux-pass", "feat"} {
		if strings.Contains(open, secret) {
			t.Errorf("the clear part names %q: %s", secret, open)
		}
	}
	plain, err := openWith(t, key, body.Buzz.Sealed)
	if err != nil {
		t.Fatal(err)
	}
	n := s.n.Session("ux")
	want := `{"kind":"review","n":` + itoa(n) + `,"commits":3,"files":4,"added":212,"removed":38,"why":["ci","secrets"]}`
	if string(plain) != want {
		t.Fatalf("sealed %s\nwant   %s", plain, want)
	}
	if body.Buzz.N != n {
		t.Fatalf("buzz.n %d, want %d", body.Buzz.N, n)
	}
	if id := sample.PhoneID(reviewDoc("", "").Sessions[0]); body.Buzz.ID != id {
		t.Fatalf("buzz.id %q, want the session's phone id %q", body.Buzz.ID, id)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// A new waiting head buzzes once; later docs of the same head do not; a
// newer head buzzes again. A review that went out unreviewed or cannot be
// read does not buzz: it waits in NEEDS YOU. A branch ready for review
// never buzzes.
func TestOneBuzzPerHead(t *testing.T) {
	r := &fakeRelay{}
	p, _ := reviewPhone(t, "a")
	c := &clock{t: t0}
	s := newSender(t, r, c, p)
	for i, step := range []struct {
		head, state string
		buzzes      int
	}{
		{"aaa", "waits", 1},
		{"aaa", "waits", 0},
		{"aaa", "cannot-read", 0},
		{"aaa", "waits", 0},
		{"bbb", "waits", 1},
		{"ccc", "pushed-unreviewed", 0},
		{"ddd", "ready", 0}, // a quiet card on the phone, never a buzz
	} {
		c.add(time.Minute)
		s.handle(reviewDoc(step.head, step.state))
		if got := len(ofKind(r.take(), "device")); got != step.buzzes {
			t.Fatalf("step %d (%s %s): %d buzzes, want %d", i, step.head, step.state, got, step.buzzes)
		}
	}
}

// A phone that registered before reviews (no reads) gets no review buzz.
func TestOlderConsoleGetsNoReviews(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "old", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	s.handle(reviewDoc("aaa", "waits"))
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("an older phone got %+v", ev)
	}
}

// A review that waits, went out unreviewed or cannot be read needs the
// owner, as on the desk: it counts in the island's need and leads it.
func TestLiveActivityCountsReviews(t *testing.T) {
	for _, st := range []string{"waits", "pushed-unreviewed", "cannot-read"} {
		n := openNumbers(t, t.TempDir())
		d := reviewDoc("aaa", st)
		d.Sessions = append(d.Sessions, sess("burn", true, t0))
		got := Build(d, fp, n, t0)
		if got.Need != 1 || len(got.Needs) != 1 || got.Needs[0] != (Need{N: n.Session("ux"), Kind: "review", ID: sample.PhoneID(d.Sessions[0])}) {
			t.Errorf("%s: need %d %+v", st, got.Need, got.Needs)
		}
		if got.Top == nil || got.Top.N != n.Session("ux") || got.Top.State != "waits" {
			t.Errorf("%s: top %+v", st, got.Top)
		}
	}
	for _, st := range []string{"ok", "ready"} { // a branch ready for review blocks nothing
		n := openNumbers(t, t.TempDir())
		if got := Build(reviewDoc("aaa", st), fp, n, t0); got.Need != 0 {
			t.Errorf("a review that is %s counts: %+v", st, got.Needs)
		}
	}
}

// Hostile: a rule proposal never buzzes, and no buzz carries a comment's
// words: the comments go only over the phone's connection.
func TestProposalIsNoBuzz(t *testing.T) {
	r := &fakeRelay{}
	p, key := reviewPhone(t, "a")
	s := newSender(t, r, &clock{t: t0}, p)
	d := reviewDoc("3f9a2c1e", "pushed-unreviewed")
	d.Proposals = []review.Proposal{{ID: "p1", Repo: "acme/app", Rule: "Say which file and why.", Slug: "say-which-file-and-why", Session: "ux-pass",
		Comments: []review.Comment{{File: "a.go", Line: 1, Text: "Skipped with no word. Say which file and why."}}}}
	s.handle(d)
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("a proposal buzzed: %+v", ev)
	}
	d.Reviews[0].State = "waits"
	s.handle(d)
	for _, ev := range r.take() {
		plain := string(ev.Payload)
		var body buzzBody
		if json.Unmarshal(ev.Payload, &body) == nil && len(body.Buzz.Sealed) > 0 {
			if b, err := openWith(t, key, body.Buzz.Sealed); err == nil {
				plain += string(b)
			}
		}
		for _, words := range []string{"Skipped", "which file", "say-which"} {
			if strings.Contains(plain, words) {
				t.Errorf("a %s event carries %q: %s", ev.Kind, words, plain)
			}
		}
	}
}

// The island counts reviews only for a phone that reads them: an older
// app's Live Activity shows no review it cannot open.
func TestLiveActivityCountsReviewsForReadersOnly(t *testing.T) {
	r := &fakeRelay{}
	reader, _ := phone(t, "new", false, true)
	reader.Reads = []string{"review"}
	older, _ := phone(t, "old", false, true)
	s := newSender(t, r, &clock{t: t0}, reader, older)
	s.handle(reviewDoc("aaa", "waits"))
	need := map[string]int{}
	for _, ev := range ofKind(r.take(), "start") {
		var b liveBody
		if err := json.Unmarshal(ev.Payload, &b); err != nil {
			t.Fatal(err)
		}
		need[ev.Target] = b.APS.State.Need
	}
	if len(need) != 2 || need["start-new"] != 1 || need["start-old"] != 0 {
		t.Fatalf("need by start token %v, want start-new 1, start-old 0", need)
	}
}

// A session with no id still counts its review, by its name, as the desk
// counts it.
func TestAReviewOfASessionWithNoIDCounts(t *testing.T) {
	n := openNumbers(t, t.TempDir())
	d := reviewDoc("aaa", "waits")
	d.Sessions[0].SessionID = ""
	if got := Build(d, fp, n, t0); got.Need != 1 {
		t.Fatalf("need %d %+v, want 1", got.Need, got.Needs)
	}
}

// A busy session whose review needs the owner counts once: in the need,
// not in the burn, as on the desk.
func TestABurningReviewCountsOnce(t *testing.T) {
	n := openNumbers(t, t.TempDir())
	d := reviewDoc("aaa", "waits")
	d.Sessions[0].Busy = true
	got := Build(d, fp, n, t0)
	if got.Need != 1 || got.Burn != 0 {
		t.Fatalf("need %d burn %d, want 1 and 0", got.Need, got.Burn)
	}
}

// A review buzz keeps the 30 s of every buzz: five heads in 30 s buzz
// once, and the window that opens after them buzzes the newest. A session
// the owner parked does not buzz.
func TestReviewBuzzRespectsBuzzEvery(t *testing.T) {
	r := &fakeRelay{}
	p, key := reviewPhone(t, "a")
	c := &clock{t: t0}
	s := newSender(t, r, c, p)
	buzzes := 0
	for _, head := range []string{"h1", "h2", "h3", "h4", "h5"} {
		s.handle(reviewDoc(head, "waits"))
		buzzes += len(ofKind(r.take(), "device"))
		c.add(6 * time.Second)
	}
	if buzzes != 1 {
		t.Fatalf("5 heads in 30 s: %d buzzes, want 1", buzzes)
	}
	c.add(buzzEvery)
	s.handle(reviewDoc("h5", "waits"))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("the window opened: %d buzzes, want 1 for the newest head", len(ev))
	}
	var body buzzBody
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	if _, err := openWith(t, key, body.Buzz.Sealed); err != nil {
		t.Fatal(err)
	}

	parked := reviewDoc("h6", "waits")
	parked.Holds = []holds.Hold{{SessionID: "ux", By: holds.ByYou}}
	c.add(time.Minute)
	s.handle(parked)
	if ev := ofKind(r.take(), "device"); len(ev) != 0 {
		t.Fatalf("a parked session buzzed: %+v", ev)
	}
}

// Two sessions share a name: the review leads, and buzzes, as the one in
// its pane only.
func TestReviewFollowsThePane(t *testing.T) {
	a, b := sess("a", false, t0), sess("b", false, t0)
	a.Name, b.Name = "api-fix", "api-fix"
	d := doc([]sample.Session{a, b}, nil)
	d.Reviews = []review.Summary{{Session: "api-fix", Pane: b.Pane, Head: "3f9a2c1e", Commits: 1, Files: 1, State: "waits"}}
	r := &fakeRelay{}
	p, _ := reviewPhone(t, "a")
	s := newSender(t, r, &clock{t: t0}, p)
	got := Build(d, fp, s.n, t0)
	if got.Top == nil || got.Top.N != s.n.Session("b") || got.Need != 1 {
		t.Fatalf("top %+v, need %d: want b's review alone", got.Top, got.Need)
	}
	s.handle(d)
	ev := ofKind(r.take(), "device")
	var body buzzBody
	if len(ev) != 1 || json.Unmarshal(ev[0].Payload, &body) != nil || body.Buzz.ID != idOf("b") {
		t.Fatalf("buzz events %+v, want one for b", ev)
	}
}

// One session with two waiting reviews, on two branches: each head buzzes
// once, however many docs come after, and they never take turns.
func TestTwoReviewsOneSessionBuzzOnce(t *testing.T) {
	r := &fakeRelay{}
	p, _ := reviewPhone(t, "a")
	c := &clock{t: t0}
	s := newSender(t, r, c, p)
	d := reviewDoc("aaa", "waits")
	second := d.Reviews[0]
	second.Branch, second.Head = "other", "bbb"
	d.Reviews = append(d.Reviews, second)
	buzzes := 0
	for range 6 {
		c.add(31 * time.Second)
		s.handle(d)
		buzzes += len(ofKind(r.take(), "device"))
	}
	if buzzes != 2 {
		t.Fatalf("%d buzzes over 6 identical docs, want 2: one per head", buzzes)
	}
}

// A push that changes no file but rewrites history buzzes with the
// commits it drops, not as a bare 0 commits and 0 files.
func TestARewriteBuzzSaysWhatItDrops(t *testing.T) {
	r := &fakeRelay{}
	p, key := reviewPhone(t, "a")
	s := newSender(t, r, &clock{t: t0}, p)
	d := reviewDoc("3f9a2c1e", "waits")
	d.Reviews[0].Commits, d.Reviews[0].Files, d.Reviews[0].Added, d.Reviews[0].Removed, d.Reviews[0].Drops = 0, 0, 0, 0, 2
	d.Reviews[0].Why = []review.Reason{{Label: "history"}}
	s.handle(d)
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v, want one", ev)
	}
	var body buzzBody
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	plain, err := openWith(t, key, body.Buzz.Sealed)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"kind":"review","n":` + itoa(s.n.Session("ux")) + `,"commits":0,"files":0,"added":0,"removed":0,"why":["history"],"drops":2}`; string(plain) != want {
		t.Fatalf("sealed %s\nwant   %s", plain, want)
	}
}

// TestAHeldSessionsReviewNeedsNothing: a held session shows only in HELD:
// its review counts in no need, leads nothing and buzzes no phone,
// whoever holds it (owner, 2026-12-09).
func TestAHeldSessionsReviewNeedsNothing(t *testing.T) {
	for _, by := range []string{holds.ByYou, holds.ByStoker} {
		n := openNumbers(t, t.TempDir())
		d := reviewDoc("aaa", "waits")
		d.Sessions = append(d.Sessions, sess("burn", true, t0))
		d.Holds = []holds.Hold{{SessionID: "ux", By: by}}
		got := Build(d, fp, n, t0)
		if got.Need != 0 || len(got.Needs) != 0 || got.Top == nil || got.Top.N != n.Session("burn") {
			t.Errorf("held by %s: need %d %+v top %+v, want nothing needed and burn on top", by, got.Need, got.Needs, got.Top)
		}
	}
}
