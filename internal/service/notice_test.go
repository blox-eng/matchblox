package service

import (
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/transport"
)

func post(s *Service, pane string, texts ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, _ := s.sessionAtLocked(pane)
	for _, t := range texts {
		s.chainsLocked().Post(memberOf(x), t, s.now())
	}
}

// branchGit is newsGit with a branch on each worktree.
func branchGit(s *Service, branches ...string) {
	wts := make([]gitscan.Worktree, len(newsGit.Repos[0].Worktrees))
	for i, wt := range newsGit.Repos[0].Worktrees {
		wts[i] = gitscan.Worktree{Path: wt.Path, Branch: branches[i]}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur.Git = &gitscan.Report{Repos: []gitscan.Repo{{Path: newsGit.Repos[0].Path, Worktrees: wts}}}
}

func TestNewsGivesItemsThenEmpties(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:2], "%1", "%2")
	post(s, "%2", "peer-send finished", "peer-send committed 1 file in go.mod")
	want := "[matchblox] since your last turn:\n  peer-send finished\n  peer-send committed 1 file in go.mod"
	if got := told(s, proto.News{Pane: "%2", SessionID: "n2", Event: "UserPromptSubmit"}); got != want {
		t.Fatalf("news = %q, want %q", got, want)
	}
	if got := told(s, proto.News{Pane: "%2", SessionID: "n2", Event: "PostToolUse"}); got != "" {
		t.Fatalf("second news = %q, want none", got)
	}
}

func TestNoticeOncePerPairUntilABranchChange(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:2])
	branchGit(s, "main", "peer-send", "www")
	want := "[matchblox] two also works in matchblox, on main.\n  To hear from it, run: matchblox chain two"
	if got := told(s, proto.News{Pane: "%1"}); got != want {
		t.Fatalf("first news = %q, want %q", got, want)
	}
	if got := told(s, proto.News{Pane: "%1"}); got != "" {
		t.Fatalf("second news = %q, want none", got)
	}
	branchGit(s, "feat/x", "peer-send", "www")
	want = "[matchblox] two also works in matchblox, on feat/x.\n  To hear from it, run: matchblox chain two"
	if got := told(s, proto.News{Pane: "%1"}); got != want {
		t.Fatalf("after two's branch change = %q, want %q", got, want)
	}
	if got := told(s, proto.News{Pane: "%2"}); got != "[matchblox] peer-send also works in matchblox, on peer-send.\n  To hear from it, run: matchblox chain peer-send" {
		t.Fatalf("two's own notice = %q", got)
	}
}

func TestNoticeOffInConfig(t *testing.T) {
	cfg := config.Default()
	cfg.Chains.Notice = false
	if New(cfg, nil, nil).ChainsNotice {
		t.Fatal("[chains] notice = false did not reach the service")
	}
	if !New(config.Default(), nil, nil).ChainsNotice {
		t.Fatal("the notice is off by default")
	}
	s, _ := newsTest(t, newsSessions, "%1", "%2")
	s.ChainsNotice = false
	post(s, "%1", "two finished")
	if got := told(s, proto.News{Pane: "%1"}); got != "[matchblox] since your last turn:\n  two finished" {
		t.Fatalf("news = %q, want the item and no notice", got)
	}
}

func TestNewsBlocksInboxThenNotice(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:3], "%1", "%2")
	branchGit(s, "main", "peer-send", "www")
	post(s, "%2", "peer-send finished")
	if got := told(s, proto.News{Pane: "%2"}); got != "[matchblox] since your last turn:\n  peer-send finished\n\n"+
		"[matchblox] three also works in matchblox, on www.\n  To hear from it, run: matchblox chain three" {
		t.Fatalf("two's news = %q", got)
	}
}

// TestNewsAnswersOnlyItsOwnPane: a hook hears the news of the pane its
// process runs in, and of no other.
func TestNewsAnswersOnlyItsOwnPane(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:2], "%1", "%2")
	s.PeerPane = func(pid int) string { return map[int]string{100: "%2"}[pid] }
	post(s, "%2", "peer-send finished")
	if got := newsOver(t, s, 31337, proto.News{Pane: "%2", SessionID: "n2"}, true); got != "" {
		t.Fatalf("another process heard %q", got)
	}
	if got := newsOver(t, s, 100, proto.News{Pane: "%2", SessionID: "n2"}, true); got != "[matchblox] since your last turn:\n  peer-send finished" {
		t.Fatalf("the pane's own hook heard %q", got)
	}
}

// told is the news of n, heard.
func told(s *Service, n proto.News) string {
	d := s.news(n)
	s.heard(d)
	return d.text
}

// newsOver asks for n over the socket as the process pid, and reads the
// reply; heard: then says it heard it. It returns once the service is done.
func newsOver(t *testing.T, s *Service, pid int, n proto.News, heard bool) string {
	t.Helper()
	x, y := net.Pipe()
	done := make(chan struct{})
	go func() { _ = s.HandlePeer(t.Context(), transport.NewConn(y), pid); close(done) }()
	c := transport.NewConn(x)
	next(t, c, proto.KindHello)
	go func() { _ = c.Send(proto.KindNews, "", n) }()
	env, err := recv(t, c, "news")
	var r proto.NewsReply
	if err != nil || env.Kind != proto.KindNews || json.Unmarshal(env.Body, &r) != nil {
		r.Text = ""
	}
	if heard {
		_ = c.Send(proto.KindNews, "", struct{}{})
	}
	c.Close()
	<-done
	return r.Text
}

// TestNewsAHookDidNotHearComesBack: a hook that reads the reply and goes
// without saying it heard it leaves the news, the requests and the notices
// for the next ask.
func TestNewsAHookDidNotHearComesBack(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:2], "%1", "%2")
	s.PeerPane = func(pid int) string { return map[int]string{100: "%2"}[pid] }
	post(s, "%2", "peer-send finished")
	want := "[matchblox] since your last turn:\n  peer-send finished"
	if got := newsOver(t, s, 100, proto.News{Pane: "%2", SessionID: "n2"}, false); got != want {
		t.Fatalf("first ask = %q", got)
	}
	if got := newsOver(t, s, 100, proto.News{Pane: "%2", SessionID: "n2"}, true); got != want {
		t.Fatalf("after a hook that did not hear = %q, want %q", got, want)
	}
	if got := newsOver(t, s, 100, proto.News{Pane: "%2", SessionID: "n2"}, true); got != "" {
		t.Fatalf("heard news came back: %q", got)
	}
}

func TestANoticeAHookDidNotHearIsToldAgain(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:2])
	s.PeerPane = func(pid int) string { return map[int]string{100: "%1"}[pid] }
	branchGit(s, "main", "peer-send", "www")
	first := newsOver(t, s, 100, proto.News{Pane: "%1"}, false)
	if !strings.Contains(first, "two also works in") {
		t.Fatalf("first ask = %q", first)
	}
	if got := newsOver(t, s, 100, proto.News{Pane: "%1"}, true); got != first {
		t.Fatalf("after a hook that did not hear = %q, want %q", got, first)
	}
	if got := newsOver(t, s, 100, proto.News{Pane: "%1"}, true); got != "" {
		t.Fatalf("a heard notice came back: %q", got)
	}
}

// TestNewsNotHeardInTimeComesBack: a hook that holds the line and says
// nothing gives the news back after newsHeardWait.
func TestNewsNotHeardInTimeComesBack(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:2], "%1", "%2")
	s.PeerPane = func(pid int) string { return map[int]string{100: "%2"}[pid] }
	post(s, "%2", "peer-send finished")
	x, y := net.Pipe()
	done := make(chan struct{})
	go func() { _ = s.HandlePeer(t.Context(), transport.NewConn(y), 100); close(done) }()
	c := transport.NewConn(x)
	defer c.Close()
	next(t, c, proto.KindHello)
	go func() { _ = c.Send(proto.KindNews, "", proto.News{Pane: "%2", SessionID: "n2"}) }()
	start := time.Now()
	next(t, c, proto.KindNews)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the service waits for the hook forever")
	}
	if d := time.Since(start); d < newsHeardWait/2 {
		t.Fatalf("gave up after %v", d)
	}
	if got := told(s, proto.News{Pane: "%2", SessionID: "n2"}); got != "[matchblox] since your last turn:\n  peer-send finished" {
		t.Fatalf("after the wait = %q", got)
	}
}

// TestNewsWithNoPeerCredentialsIsNone: with no pid the service cannot tell
// whose hook asks, so it answers nothing and takes nothing.
func TestNewsWithNoPeerCredentialsIsNone(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:2], "%1", "%2")
	post(s, "%2", "peer-send finished")
	if got := newsOver(t, s, 0, proto.News{Pane: "%2", SessionID: "n2"}, true); got != "" {
		t.Fatalf("an unknown process heard %q", got)
	}
	if got := told(s, proto.News{Pane: "%2", SessionID: "n2"}); got != "[matchblox] since your last turn:\n  peer-send finished" {
		t.Fatalf("the news was taken: %q", got)
	}
}

// TestNewsHeldForOneHookIsNotToldToAnother: while one hook holds notices
// it has not said it heard, a second hook of the
// match is not told them too; once the first gives them back, they are.
func TestNewsHeldForOneHookIsNotToldToAnother(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:3])
	branchGit(s, "main", "peer-send", "www")
	first := s.news(proto.News{Pane: "%1"})
	if !strings.Contains(first.text, "two also works in") || !strings.Contains(first.text, "three also works in") {
		t.Fatalf("first = %q", first.text)
	}
	second := s.news(proto.News{Pane: "%1"})
	if second.text != "" {
		t.Fatalf("a second hook was told the held news: %q", second.text)
	}
	s.unheard(second)
	s.unheard(first)
	if got := told(s, proto.News{Pane: "%1"}); got != first.text {
		t.Fatalf("after the give-back = %q, want %q", got, first.text)
	}
	if got := told(s, proto.News{Pane: "%1"}); got != "" {
		t.Fatalf("heard news came back: %q", got)
	}
}

// TestAClearedChatHearsItsChainOnce: a /clear keeps the pane, pid and start
// under a new session id; the new conversation hears once who it is chained
// with, and how to leave.
func TestAClearedChatHearsItsChainOnce(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:3], "%1", "%2", "%3")
	s.ChainsNotice = false
	cleared := slices.Clone(newsSessions[:3])
	cleared[1].SessionID = "n2-new"
	chainSample(s, cleared...)
	want := "[matchblox] you are chained with peer-send, three. To leave, run: matchblox unchain"
	if got := told(s, proto.News{Pane: "%2", SessionID: "n2-new"}); got != want {
		t.Fatalf("first news = %q, want %q", got, want)
	}
	if got := told(s, proto.News{Pane: "%2", SessionID: "n2-new"}); got != "" {
		t.Fatalf("second news = %q, want none", got)
	}
	if got := told(s, proto.News{Pane: "%1"}); got != "" {
		t.Fatalf("a mate heard the clear: %q", got)
	}
}

// TestAClearThroughAnUnreadIDIsTold: a sample that reads no session id
// mid-clear (Codex's /new, a session file being rewritten) does not hide
// the clear that follows.
func TestAClearThroughAnUnreadIDIsTold(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:3], "%1", "%2", "%3")
	s.ChainsNotice = false
	unread := slices.Clone(newsSessions[:3])
	unread[1].SessionID = ""
	chainSample(s, unread...)
	cleared := slices.Clone(newsSessions[:3])
	cleared[1].SessionID = "n2-new"
	chainSample(s, cleared...)
	want := "[matchblox] you are chained with peer-send, three. To leave, run: matchblox unchain"
	if got := told(s, proto.News{Pane: "%2", SessionID: "n2-new"}); got != want {
		t.Fatalf("news = %q, want %q", got, want)
	}
}

// TestAHeldClearedLineComesBackUnheard: while one hook holds the cleared
// line no other hook is told it, and a hook that never hears it gives it
// back.
func TestAHeldClearedLineComesBackUnheard(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:3], "%1", "%2", "%3")
	s.ChainsNotice = false
	cleared := slices.Clone(newsSessions[:3])
	cleared[1].SessionID = "n2-new"
	chainSample(s, cleared...)
	n := proto.News{Pane: "%2", SessionID: "n2-new"}
	d := s.news(n)
	if !strings.Contains(d.text, "you are chained with") {
		t.Fatalf("first news = %q, want the cleared line", d.text)
	}
	if got := s.news(n); strings.Contains(got.text, "you are chained with") {
		t.Fatalf("a second hook was told a held line: %q", got.text)
	}
	s.unheard(d)
	if got := told(s, n); !strings.Contains(got, "you are chained with") {
		t.Fatalf("after unheard news = %q, want the cleared line again", got)
	}
}

// TestAGoneClearedChatIsForgotten: the clear of a session that leaves
// before its next news is not kept.
func TestAGoneClearedChatIsForgotten(t *testing.T) {
	s, _ := newsTest(t, newsSessions[:3], "%1", "%2", "%3")
	s.ChainsNotice = false
	cleared := slices.Clone(newsSessions[:3])
	cleared[1].SessionID = "n2-new"
	chainSample(s, cleared...)
	chainSample(s, cleared[0], cleared[2])
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cleared) != 0 {
		t.Fatalf("cleared = %v, want none", s.cleared)
	}
}

// TestAHookReplyFitsItsLimit: a full inbox of long lines drains over several
// steps, oldest first. Only the lines a reply shows are read, and only their
// senders hear it. A match that works beside it takes room as well.
func TestAHookReplyFitsItsLimit(t *testing.T) {
	for name, letter := range map[string]string{"letters": "x", "emoji": "🔥"} { // an emoji counts as two
		t.Run(name, func(t *testing.T) {
			h := newSendHost(t, busyMate)
			for i := range chains.MessagesMax {
				if res := h.send(t, "%2", fmt.Sprintf("line %03d %s", i, strings.Repeat(letter, 380))); res.Err != "" {
					t.Fatalf("line %d: %+v", i, res)
				}
			}
			h.heardBy("s1")
			next, steps := 0, 0
			for ; next < chains.MessagesMax && steps < chains.MessagesMax; steps++ {
				d := h.s.news(proto.News{Pane: "%2"})
				if n := len(utf16.Encode([]rune(d.text))); n > 9000 {
					t.Fatalf("step %d has %d characters", steps, n)
				}
				shown := strings.Count(d.text, "[from peer-send %1] line ")
				for range shown {
					if !strings.Contains(d.text, fmt.Sprintf("line %03d ", next)) {
						t.Fatalf("step %d does not show line %d in its turn", steps, next)
					}
					next++
				}
				h.s.heard(d)
				read := 0
				for _, id := range storedIDs(t, h.s) {
					if m, err := h.s.Messages.Get(id); err != nil {
						t.Fatal(err)
					} else if !m.ReadAt.IsZero() {
						read++
					}
				}
				if got := h.heardBy("s1"); shown == 0 || read != next || len(got) != min(shown, chains.NewsMax+1) {
					t.Fatalf("step %d showed %d: %d of %d are read, and the sender heard %d", steps, shown, read, next, len(got))
				}
			}
			if next != chains.MessagesMax || steps < 2 {
				t.Fatalf("%d lines in %d steps", next, steps)
			}
		})
	}
}

// TestNoticesWaitForRoom: a repo of many matches is told of over several
// hooks, each match once.
func TestNoticesWaitForRoom(t *testing.T) {
	sessions := slices.Clone(newsSessions[:1])
	for i := range 80 {
		x := newsSessions[1]
		x.Pane, x.SessionID, x.Name = fmt.Sprintf("%%%d", 100+i), fmt.Sprintf("many-%d", i), fmt.Sprintf("match-%02d-%s", i, strings.Repeat("n", 60))
		x.PID = 1000 + i
		sessions = append(sessions, x)
	}
	s, _ := newsTest(t, sessions)
	var all strings.Builder
	for range 10 {
		text := told(s, proto.News{Pane: "%1"})
		if n := len(utf16.Encode([]rune(text))); n > 9000 {
			t.Fatalf("a reply has %d characters", n)
		}
		all.WriteString(text)
	}
	for i := range 80 {
		if n := strings.Count(all.String(), fmt.Sprintf("[matchblox] match-%02d-", i)); n != 1 {
			t.Errorf("match %d was told of %d times", i, n)
		}
	}
}
