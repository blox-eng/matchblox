package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
)

// phoneCards are the review cards a paired Pocket gets in its snapshot
// after a scan.
func phoneCards(t *testing.T, w *scanWorld) []proto.PhoneReview {
	t.Helper()
	w.s.scanReviews(t.Context())
	w.s.mu.Lock()
	w.s.have = true
	w.s.mu.Unlock()
	var cards []proto.PhoneReview
	if raw := firstSnapshot(t, w.s, pocketHello)["reviews"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &cards); err != nil {
			t.Fatal(err)
		}
	}
	return cards
}

// phoneCard is the one card of the phone on pane at branch.
func phoneCard(t *testing.T, cards []proto.PhoneReview, pane, branch, state string) proto.PhoneReview {
	t.Helper()
	var got []proto.PhoneReview
	for _, c := range cards {
		if c.Pane == pane && c.Branch == branch {
			got = append(got, c)
		}
	}
	if len(got) != 1 || got[0].State != state {
		t.Fatalf("cards of %s on %s: %+v of %+v, want one %s", pane, branch, got, cards, state)
	}
	return got[0]
}

// pocketAct is Pocket's act prefix on the card's pane with in as its text.
func pocketAct(t *testing.T, w *scanWorld, prefix string, card proto.PhoneReview, in proto.ReviewAct) proto.Result {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return actAs(t, w.s, pocketHello, proto.Act{RecID: prefix + card.Pane, Text: string(raw)})
}

// phoneOpens is Pocket's review: read of card, which names its branch and
// head, and the read's files by name: exactly the card's change, base..head.
func phoneOpens(t *testing.T, w *scanWorld, card proto.PhoneReview, files ...string) proto.ReviewRead {
	t.Helper()
	res := pocketAct(t, w, proto.ReviewPrefix, card, proto.ReviewAct{Head: card.Head, ReviewFor: proto.ReviewFor{Branch: card.Branch}})
	var read proto.ReviewRead
	if res.Err != "" || json.Unmarshal(res.Body, &read) != nil {
		t.Fatalf("the phone's read of %s %s: %+v", card.Branch, card.Head, res)
	}
	r := read.Review
	var got []string
	for _, f := range r.Files {
		got = append(got, f.New)
		if len(f.Hunks) == 0 || !slices.ContainsFunc(f.Hunks[0].Lines, func(l review.Line) bool { return l.Kind == "add" && strings.HasPrefix(l.Text, f.New+" ") }) {
			t.Errorf("%s: the hunks of %s are not its change: %+v", card.Branch, f.New, f.Hunks)
		}
	}
	slices.Sort(got)
	if r.Head != card.Head || r.Base != card.Base || r.Branch != card.Branch || !slices.Equal(got, files) || len(r.Commits) != card.Commits {
		t.Fatalf("the phone's read of %s %s..%s is %s %s..%s with files %v and %d commits; want files %v and %d commits",
			card.Branch, card.Base, card.Head, r.Branch, r.Base, r.Head, got, len(r.Commits), files, card.Commits)
	}
	if strings.Contains(string(res.Body), w.repo) {
		t.Errorf("the phone's read names the folder")
	}
	return read
}

// phoneApproves is Pocket's y on card: the comments read names the push,
// and the ok for the head read binds it.
func phoneApproves(t *testing.T, w *scanWorld, card proto.PhoneReview, read proto.ReviewRead) {
	t.Helper()
	at := proto.ReviewAct{Head: card.Head, Dir: read.Dir}
	res := pocketAct(t, w, proto.ReviewCommentsPrefix, card, at)
	var body proto.ReviewComments
	if res.Err != "" || json.Unmarshal(res.Body, &body) != nil || body.For == nil {
		t.Fatalf("the phone's comments read of %s: %+v", card.Branch, res)
	}
	if body.For.Branch != card.Branch {
		t.Fatalf("the comments of %s name the push of %s", card.Branch, body.For.Branch)
	}
	at.ReviewFor = *body.For
	if res := pocketAct(t, w, proto.ReviewOKPrefix, card, at); res.Err != "" {
		t.Fatalf("the phone's y on %s %s: %+v", card.Branch, card.Head, res)
	}
	if from := w.store(card.Branch).ApprovedBy(card.Head); from != "pocket" {
		t.Fatalf("%s %s approved by %q, want pocket", card.Branch, card.Head, from)
	}
}

// commitIn commits name in dir with a line that names it.
func (w *scanWorld) commitIn(dir, name string) string {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+" is this change's\n"), 0o600); err != nil {
		w.t.Fatal(err)
	}
	w.git(dir, "add", "-A")
	w.git(dir, "commit", "-q", "-m", "change "+name)
	return w.git(dir, "rev-parse", "HEAD")
}

// twoPanes is the review world with ux-pass in %0 and api-fix in %1, both
// started in the main checkout.
func twoPanes(t *testing.T) *scanWorld {
	t.Helper()
	w, _ := reviewActWorld(t)
	w.s.mu.Lock()
	w.s.cur.Sessions = append(w.s.cur.Sessions, sample.Session{Name: "api-fix", Pane: "%1", Cwd: w.repo, PID: 10, Start: 3, SessionID: "s1"})
	w.s.mu.Unlock()
	onTestServer(w.s)
	return w
}

// pushedBy records pane's push of branch at head from dir, as its hook does.
func (w *scanWorld) pushedBy(pane, dir, branch, head string) {
	w.t.Helper()
	p := withDir(pushBy(pane), dir, branch)
	p.Head = head
	if err := recordPushTo(w.s, p); err != nil {
		w.t.Fatal(err)
	}
}

// "Wrong diff shown" (owner, 2026-12-05): two sessions in one checkout
// push two work branches; the checkout is left on the second. Each
// session's ready card opens on the phone as exactly its branch's change,
// never the checkout's HEAD nor the other session's branch, and y binds
// that card's branch and head alone.
func TestThePhoneOpensEachReadyCardOfASharedCheckout(t *testing.T) {
	w := twoPanes(t)
	featHead := w.commitIn(w.repo, "feat-a.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.pushedBy("%0", w.repo, "feat", featHead)
	w.git(w.repo, "checkout", "-q", "-b", "fix", "main")
	fixHead := w.commitIn(w.repo, "fix-b.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "fix")
	w.pushedBy("%1", w.repo, "fix", fixHead)

	cards := phoneCards(t, w)
	feat := phoneCard(t, cards, "%0", "feat", "ready")
	fix := phoneCard(t, cards, "%1", "fix", "ready")
	if len(cards) != 2 || feat.Head != featHead || fix.Head != fixHead {
		t.Fatalf("cards %+v, want feat at %s on %%0 and fix at %s on %%1", cards, featHead[:7], fixHead[:7])
	}
	featRead := phoneOpens(t, w, feat, "feat-a.txt")
	phoneOpens(t, w, fix, "fix-b.txt")
	w.git(w.repo, "checkout", "-q", "feat")
	phoneOpens(t, w, fix, "fix-b.txt")
	phoneApproves(t, w, feat, featRead)
	if w.store("fix").Approved(fixHead) {
		t.Fatal("y on feat approved fix")
	}
}

// A session started in the main checkout whose agent works and pushes in
// a worktree: its ready card opens the worktree's branch, not the main
// checkout's HEAD, and y binds it.
func TestThePhoneOpensAReadyCardPushedFromAWorktree(t *testing.T) {
	w := twoPanes(t)
	w.commitIn(w.repo, "main-checkout.txt") // feat, never pushed: no card
	wt := filepath.Join(filepath.Dir(w.repo), "wt")
	w.git(w.repo, "worktree", "add", "-q", "-b", "wt-work", wt, "main")
	head := w.commitIn(wt, "wt-c.txt")
	w.git(wt, "push", "-q", "--no-verify", "origin", "wt-work")
	w.pushedBy("%1", wt, "wt-work", head)

	cards := phoneCards(t, w)
	card := phoneCard(t, cards, "%1", "wt-work", "ready")
	if len(cards) != 1 {
		t.Fatalf("cards %+v, want wt-work's alone", cards)
	}
	phoneApproves(t, w, card, phoneOpens(t, w, card, "wt-c.txt"))
}

// A held push of the default branch ("waits") and one that went without
// review ("pushed-unreviewed"), next to the other session's ready branch
// in the same checkout: each card opens as its own change on the phone.
func TestThePhoneOpensEachCardKindOfASharedCheckout(t *testing.T) {
	w := twoPanes(t)
	w.git(w.repo, "remote", "set-head", "origin", "main")
	w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
	readyHead := w.commitIn(w.repo, "feat-a.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.pushedBy("%0", w.repo, "feat", readyHead)

	w.git(w.repo, "checkout", "-q", "main")
	if err := os.MkdirAll(filepath.Join(w.repo, ".github", "workflows"), 0o700); err != nil {
		t.Fatal(err)
	}
	unreviewed := w.commitIn(w.repo, ".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.pushedBy("%1", w.repo, "main", unreviewed)

	cards := phoneCards(t, w)
	ready := phoneCard(t, cards, "%0", "feat", "ready")
	pushed := phoneCard(t, cards, "%1", "main", "pushed-unreviewed")
	phoneOpens(t, w, ready, "feat-a.txt")
	phoneOpens(t, w, pushed, ".github/workflows/x.yml")

	w.s.PeerPane = func(int) string { return "%1" }
	held := w.commitIn(w.repo, ".github/workflows/y.yml")
	if why := pushOver(t, w.s, 4242, w.askOf("main", held)); !strings.Contains(why, "push waits") {
		t.Fatalf("the push of %s goes: %q", held[:7], why)
	}
	cards = phoneCards(t, w)
	waits := slices.IndexFunc(cards, func(c proto.PhoneReview) bool { return c.State == "waits" })
	if waits < 0 || cards[waits].Head != held || cards[waits].Pane != "%1" {
		t.Fatalf("cards %+v, want %s waiting on %%1", cards, held[:7])
	}
	phoneOpens(t, w, cards[waits], ".github/workflows/y.yml")
	phoneOpens(t, w, phoneCard(t, cards, "%0", "feat", "ready"), "feat-a.txt")
}

// Two sessions in one checkout, another in a worktree of it, and one in
// another repository: each pushed branch and head is one card on the
// phone, on the session that pushed it.
func TestOneCardPerBranchAndHeadAcrossSessions(t *testing.T) {
	w := twoPanes(t)
	featHead := w.commitIn(w.repo, "feat-a.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.pushedBy("%0", w.repo, "feat", featHead)
	wt := filepath.Join(filepath.Dir(w.repo), "wt")
	w.git(w.repo, "worktree", "add", "-q", "-b", "wt-work", wt, "main")
	wtHead := w.commitIn(wt, "wt-c.txt")
	w.git(wt, "push", "-q", "--no-verify", "origin", "wt-work")
	w.pushedBy("%2", wt, "wt-work", wtHead)

	other := filepath.Join(filepath.Dir(w.repo), "other-repo")
	otherRemote := filepath.Join(filepath.Dir(w.repo), "origin", "other.git")
	w.git(filepath.Dir(w.repo), "init", "-q", "--bare", "-b", "main", otherRemote)
	w.git(filepath.Dir(w.repo), "init", "-q", "-b", "main", other)
	w.commitIn(other, "README.md")
	w.git(other, "remote", "add", "origin", otherRemote)
	w.git(other, "push", "-q", "origin", "main")
	w.git(other, "checkout", "-q", "-b", "side")
	sideHead := w.commitIn(other, "side-d.txt")
	w.git(other, "push", "-q", "--no-verify", "origin", "side")
	w.pushedBy("%3", other, "side", sideHead)
	if err := mustRecords(t, w.s).MarkStarted(w.git(other, "rev-parse", "--path-format=absolute", "--git-common-dir")); err != nil {
		t.Fatal(err)
	}

	w.s.mu.Lock()
	w.s.cur.Sessions = append(w.s.cur.Sessions,
		sample.Session{Name: "chain-2", Pane: "%2", Cwd: w.repo, PID: 11, Start: 3, SessionID: "s2"},
		sample.Session{Name: "elsewhere", Pane: "%3", Cwd: other, PID: 12, Start: 3, SessionID: "s3"})
	w.s.mu.Unlock()
	onTestServer(w.s)

	cards := phoneCards(t, w)
	var got []string
	for _, c := range cards {
		got = append(got, c.Pane+" "+c.Branch+" "+c.Head[:7]+" "+c.State)
	}
	slices.Sort(got)
	want := []string{"%0 feat " + featHead[:7] + " ready", "%2 wt-work " + wtHead[:7] + " ready", "%3 side " + sideHead[:7] + " ready"}
	if !slices.Equal(got, want) {
		t.Fatalf("the phone's cards %q, want %q", got, want)
	}
	phoneOpens(t, w, phoneCard(t, cards, "%3", "side", "ready"), "side-d.txt")
	phoneOpens(t, w, phoneCard(t, cards, "%2", "wt-work", "ready"), "wt-c.txt")
}

// "Wrong diff shown" (owner, 2026-12-05): a Pocket build before the
// ready list reads a review with no text and draws the session's first
// card that waits or went out unreviewed. That read must open the very
// card it draws: one session whose push went out unreviewed and whose
// newer push of the branch is held has both cards.
func TestAnOlderPhonesReadOpensTheCardItDraws(t *testing.T) {
	w := twoPanes(t)
	w.git(w.repo, "remote", "set-head", "origin", "main")
	w.s.recordRemoteDefaults(w.s.remoteDefaultsOf(t.Context(), w.repo))
	w.git(w.repo, "checkout", "-q", "main")
	if err := os.MkdirAll(filepath.Join(w.repo, ".github", "workflows"), 0o700); err != nil {
		t.Fatal(err)
	}
	unreviewed := w.commitIn(w.repo, ".github/workflows/x.yml")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "main")
	w.pushedBy("%1", w.repo, "main", unreviewed)
	w.s.PeerPane = func(int) string { return "%1" }
	held := w.commitIn(w.repo, ".github/workflows/y.yml")
	if why := pushOver(t, w.s, 4242, w.askOf("main", held)); !strings.Contains(why, "push waits") {
		t.Fatalf("the push of %s goes: %q", held[:7], why)
	}
	cards := phoneCards(t, w)
	drawn := slices.IndexFunc(cards, func(c proto.PhoneReview) bool { // ReviewSnapshot.waiting(session:)
		return c.Pane == "%1" && (c.State == "waits" || c.State == "pushed-unreviewed")
	})
	if drawn < 0 || len(cards) != 2 {
		t.Fatalf("cards %+v, want two on %%1", cards)
	}
	res := actAs(t, w.s, pocketHello, proto.Act{RecID: proto.ReviewPrefix + "%1"})
	var read proto.ReviewRead
	if res.Err != "" || json.Unmarshal(res.Body, &read) != nil {
		t.Fatalf("the older phone's read: %+v", res)
	}
	if read.Review.Head != cards[drawn].Head || read.Review.Base != cards[drawn].Base {
		t.Fatalf("the older phone draws %s %s..%s and its read opens %s..%s", cards[drawn].State, cards[drawn].Base[:7], cards[drawn].Head[:7], read.Review.Base[:7], read.Review.Head[:7])
	}
}

// A card the phone still draws whose head the session pushed past opens
// no other change: the read says the card moved, never shows the newer
// card's diff under the older card.
func TestThePhoneReadOfAMovedCardOpensNoOther(t *testing.T) {
	w := twoPanes(t)
	first := w.commitIn(w.repo, "feat-a.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.pushedBy("%0", w.repo, "feat", first)
	old := phoneCard(t, phoneCards(t, w), "%0", "feat", "ready")
	second := w.commitIn(w.repo, "feat-b.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.pushedBy("%0", w.repo, "feat", second)
	phoneCard(t, phoneCards(t, w), "%0", "feat", "ready")
	res := pocketAct(t, w, proto.ReviewPrefix, old, proto.ReviewAct{Head: old.Head, ReviewFor: proto.ReviewFor{Branch: old.Branch}})
	if res.Err != "ux-pass pushed a newer commit to feat · open it again" || len(res.Body) != 0 {
		t.Fatalf("the read of %s after %s: %+v", first[:7], second[:7], res)
	}
}

// A card the phone still draws that left the list, here approved, opens
// nothing: the read says the review is done, never "a newer commit", also
// while the checkout's HEAD is still the card's head.
func TestThePhoneReadOfADoneCardSaysSo(t *testing.T) {
	w := twoPanes(t)
	head := w.commitIn(w.repo, "feat-a.txt")
	w.git(w.repo, "push", "-q", "--no-verify", "origin", "feat")
	w.pushedBy("%0", w.repo, "feat", head)
	card := phoneCard(t, phoneCards(t, w), "%0", "feat", "ready")
	phoneApproves(t, w, card, phoneOpens(t, w, card, "feat-a.txt"))
	if left := phoneCards(t, w); slices.ContainsFunc(left, func(c proto.PhoneReview) bool { return c.Pane == "%0" }) {
		t.Fatalf("the approved card stays: %+v", left)
	}
	res := pocketAct(t, w, proto.ReviewPrefix, card, proto.ReviewAct{Head: card.Head, ReviewFor: proto.ReviewFor{Branch: card.Branch}})
	if res.Err != "this review is done · it left the list" || len(res.Body) != 0 {
		t.Fatalf("the read of the approved %s: %+v", head[:7], res)
	}
}
