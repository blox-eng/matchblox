package service

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/gitread"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// ownerHost is a sendHost with [chains] send = "owner". peer-send in %1 is
// chained with mate in %2 and mate-2 in %4; stranger in %3 is in no chain.
// remotes are the origins of the folders: each pane's is /src/<pane>.
func ownerHost(t *testing.T, mate sample.Session, remotes map[string]string) *sendHost {
	t.Helper()
	h := newSendHost(t, mate)
	h.s.ChainsSend = "owner"
	h.cwds = map[string]string{}
	for _, p := range []string{"%1", "%2", "%3", "%4"} {
		h.cwds[p] = "/src/" + p
	}
	h.s.Git = func(dir string, args ...string) (string, error) {
		// Another goroutine may hold it for a moment; the caller would for good.
		for end := time.Now().Add(time.Second); !h.s.mu.TryLock(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Error("git runs under s.mu")
				return "", errors.New("under s.mu")
			}
		}
		h.s.mu.Unlock()
		if !slices.Equal(args, []string{"remote", "get-url", "origin"}) {
			return "", errors.New("unexpected git " + strings.Join(args, " "))
		}
		url, ok := remotes[strings.TrimPrefix(dir, "/src/")]
		if !ok {
			return "", errors.New("no such remote 'origin'")
		}
		return url + "\n", nil
	}
	h.publish(mate)
	return h
}

// heardBy empties the inbox of the session id.
func (h *sendHost) heardBy(id string) []string {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	return h.s.chainsLocked().Take(chains.Member{SessionID: id}).Texts()
}

const (
	acmeAPI = "git@github.com:acme/api.git"
	acmeWeb = "https://github.com/acme/web"
	globex  = "https://github.com/globex/web.git"
)

// TestAForgedRemoteHasNoOwner: only a remote on github.com itself names an
// owner; one that looks like it names none.
func TestAForgedRemoteHasNoOwner(t *testing.T) {
	for url, want := range map[string]string{
		acmeAPI:                                    "acme",
		acmeWeb:                                    "acme",
		"ssh://git@github.com/Acme/x.git":          "acme",
		"ssh://git@github.com:22/acme/x":           "acme",
		"https://GitHub.com/acme/x/":               "acme",
		"https://evil.example/github.com/acme/x":   "",
		"git@github.com.evil:acme/x":               "",
		"https://github.com.evil.example/acme/x":   "",
		"https://github.com@evil.example/acme/x":   "",
		"https://evil.example/acme/x#github.com":   "",
		"https://github.com:8443/acme/x":           "",
		"https://github.com/acme/x/y":              "",
		"https://github.com/acme":                  "",
		"https://github.com//x":                    "",
		"https://github.com/../acme/x":             "",
		"https://github.com/%61cme/x":              "acme", // the same path, escaped
		"https://github.com/acm%D0%B5/x":           "",     // a Cyrillic letter
		"https://gitlab.com/acme/x":                "",
		"acme/x":                                   "", // a folder
		"gh:acme/x":                                "", // an ssh host named gh
		"/src/github.com/acme/x":                   "",
		"file:///github.com/acme/x":                "",
		"https://github.com/acme/x\nhttps://evil/": "",
		"": "",
	} {
		if got := githubOwner(url); got != want {
			t.Errorf("the owner of %q = %q, want %q", url, got, want)
		}
	}
}

func TestOneOwnerNeedsNoChain(t *testing.T) {
	h := ownerHost(t, idleMate, map[string]string{"%1": acmeAPI, "%3": acmeWeb})
	if res := h.send(t, "%3", "hi"); res.Err != "" || res.Note != "sent" {
		t.Fatalf("%+v", res)
	}
	if got := typedLine(h.keys()); !slices.Equal(got, []string{"[from peer-send %1] hi"}) {
		t.Fatalf("typed %q", got)
	}
}

func TestOwnersCompareWithoutCase(t *testing.T) {
	h := ownerHost(t, idleMate, map[string]string{"%1": acmeAPI, "%3": "https://github.com/ACME/web"})
	if res := h.send(t, "%3", "hi"); res.Err != "" {
		t.Fatalf("%+v", res)
	}
}

// refusedToStranger sends to stranger and wants a refusal that names the
// command that helps, with no key typed and nothing in an inbox.
func refusedToStranger(t *testing.T, h *sendHost, why string) {
	t.Helper()
	res := h.send(t, "%3", "hi")
	if !strings.Contains(res.Err, why) || !strings.Contains(res.Err, "matchblox chain stranger") || res.Note != "" {
		t.Fatalf("%+v, want a refusal with %q and the chain command", res, why)
	}
	if k := h.keys(); len(k) != 0 {
		t.Fatalf("ran %q", k)
	}
	if got := h.heardBy("s3"); len(got) != 0 {
		t.Fatalf("stranger's inbox = %q", got)
	}
}

func TestAnotherOwnerNeedsAChain(t *testing.T) {
	h := ownerHost(t, idleMate, map[string]string{"%1": acmeAPI, "%2": globex, "%3": globex})
	refusedToStranger(t, h, "another GitHub owner")
	if res := h.send(t, "%2", "hi"); res.Err != "" { // the chain reaches across owners
		t.Fatalf("to a chain mate: %+v", res)
	}
}

func TestNoRepositoryNeedsAChain(t *testing.T) {
	h := ownerHost(t, idleMate, map[string]string{"%1": acmeAPI})
	refusedToStranger(t, h, "no GitHub owner")
}

// TestAnOwnerThatCannotBeReadNeedsAChain: two that cannot be read are not
// one owner.
func TestAnOwnerThatCannotBeReadNeedsAChain(t *testing.T) {
	h := ownerHost(t, idleMate, nil)
	h.s.Git = func(string, ...string) (string, error) { return "", errors.New("timed out") }
	refusedToStranger(t, h, "no GitHub owner")
}

func TestSendChainKeepsToTheChain(t *testing.T) {
	h := ownerHost(t, idleMate, map[string]string{"%1": acmeAPI, "%3": acmeWeb})
	h.s.ChainsSend = "chain"
	refusedToStranger(t, h, "stranger is not in your chain")
}

func TestChainOffTakesNoMessage(t *testing.T) {
	h := ownerHost(t, busyMate, map[string]string{"%1": acmeAPI, "%2": acmeWeb, "%3": acmeWeb})
	if res := h.send(t, "%2", "waits"); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	for _, p := range []string{"%2", "%3"} {
		if res := h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "off", From: p}); res.Err != "" {
			t.Fatalf("%+v", res)
		}
		res := h.send(t, p, "hi")
		if !strings.Contains(res.Err, "takes no messages") || !strings.Contains(res.Err, "matchblox chain --on") {
			t.Fatalf("to %s, which is off: %+v", p, res)
		}
	}
	if k := h.keys(); len(k) != 0 {
		t.Fatalf("ran %q", k)
	}
	h.publish(busyMate)
	if got := h.heardBy("s1"); !slices.Contains(got, "mate did not get your line: it takes no messages now") {
		t.Fatalf("the sender of the line that waited heard %q", got)
	}
}

// TestAWaitingMessageIsCheckedAgain: a line kept for later goes only while
// its sender may still send it, by each way it can go.
func TestAWaitingMessageIsCheckedAgain(t *testing.T) {
	for name, agent := range map[string]string{"typed at rest": "claude", "a Codex rest": "codex", "heard at a step": "hook"} {
		for move, allowed := range map[string]bool{globex: false, acmeAPI: true} {
			t.Run(name+" "+move, func(t *testing.T) {
				mate := busyMate
				if agent == "codex" {
					mate.Agent = "codex"
				}
				remotes := map[string]string{"%1": acmeAPI, "%2": acmeWeb, "new": move}
				h := ownerHost(t, mate, remotes)
				h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "-", From: "%1"}) // only the owner links them
				if res := h.send(t, "%2", "hi"); res.Err != "" || res.Note == "" {
					t.Fatalf("%+v", res)
				}
				h.cwds["%2"] = "/src/new"
				mate.Status, mate.Busy = "idle", false
				h.publish(mate)
				heard := ""
				if agent == "hook" {
					d := h.s.news(proto.News{Pane: "%2"})
					heard = d.text
					h.s.heard(d)
				} else {
					h.s.deliverAtRest(night0)
					heard = strings.Join(typedLine(h.keys()), "\n")
				}
				if got := strings.Contains(heard, "[from peer-send %1] hi"); got != allowed {
					t.Fatalf("mate heard %q; allowed: %v", heard, allowed)
				}
				h.publish(mate)
				told := strings.Join(h.heardBy("s1"), "\n")
				if got := strings.Contains(told, "mate did not get your line"); got == allowed {
					t.Fatalf("the sender heard %q; allowed: %v", told, allowed)
				}
			})
		}
	}
}

// TestAMessageOutlivesItsSender: an agent that sends its word and ends has
// still sent it, when its owner was the receiver's.
func TestAMessageOutlivesItsSender(t *testing.T) {
	h := ownerHost(t, busyMate, map[string]string{"%1": acmeAPI, "%2": acmeWeb})
	h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "-", From: "%1"})
	if res := h.send(t, "%2", "hi"); res.Err != "" {
		t.Fatalf("%+v", res)
	}
	mate := busyMate
	mate.Pane, mate.SessionID, mate.Name, mate.Cwd = "%2", "s2", "mate", "/src/%2"
	h.s.publish(sample.Snapshot{At: night0, Sessions: []sample.Session{mate}}, func(state.Doc) {})
	if d := h.s.news(proto.News{Pane: "%2"}); !strings.Contains(d.text, "[from peer-send %1] hi") {
		t.Fatalf("mate heard %q", d.text)
	}
}

// TestLeavingAChainKeepsAnOwnersMessage: a line that needs no chain stays
// when its receiver leaves them all.
func TestLeavingAChainKeepsAnOwnersMessage(t *testing.T) {
	for _, leave := range []string{"-", "-*"} {
		h := ownerHost(t, busyMate, map[string]string{"%1": acmeAPI, "%2": acmeWeb})
		h.send(t, "%2", "hi")
		h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + leave, From: "%2"})
		h.publish(busyMate)
		if d := h.s.news(proto.News{Pane: "%2"}); !strings.Contains(d.text, "[from peer-send %1] hi") {
			t.Fatalf("after %s mate heard %q", leave, d.text)
		}
	}
}

func TestAnOwnerIsKeptForAMinute(t *testing.T) {
	remotes := map[string]string{"%1": acmeAPI}
	h := ownerHost(t, idleMate, remotes)
	now := night0
	h.s.Now = func() time.Time { return now }
	for _, c := range []struct {
		after time.Duration
		url   string
		want  string
	}{{0, acmeAPI, "acme"}, {59 * time.Second, globex, "acme"}, {time.Minute, globex, "globex"}} {
		now, remotes["%1"] = night0.Add(c.after), c.url
		if got, err := h.s.repoOwner("/src/%1"); got != c.want || err != nil {
			t.Fatalf("after %s the owner = %q, %v, want %q", c.after, got, err, c.want)
		}
	}
	if got, err := h.s.repoOwner("/src/none"); got != "" || err == nil {
		t.Fatalf("a folder that cannot be read has the owner %q, %v", got, err)
	}
	remotes["none"] = acmeAPI
	if got, err := h.s.repoOwner("/src/none"); got != "acme" || err != nil {
		t.Fatalf("a failed read was kept: %q, %v", got, err)
	}
}

// TestAnUnchainedInboxOutlivesARestartAndAClear: a session in no chain
// keeps the lines that wait for it while its pane or its record lives.
func TestAnUnchainedInboxOutlivesARestartAndAClear(t *testing.T) {
	s, one, two := rebootPair(t)
	one.Cwd, two.Cwd = "/src/one", "/src/two"
	s.ChainsSend = "owner"
	s.Git = func(string, ...string) (string, error) { return acmeAPI, nil }
	s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "-", From: "%1"})
	chainInbox(s, two) // the news of it
	two.Status, two.Busy = "busy", true
	publishOn(s, "100", one, two)
	res := s.act(t.Context(), proto.Act{RecID: "message:%2", Confirm: "y", Text: "hi", From: "%1", FromKnown: true, FromPlaced: true})
	if res.Err != "" || !strings.HasPrefix(res.Note, "queued for two") {
		t.Fatalf("send = %+v", res)
	}
	publishOn(s, "100", one, two)
	restart(s)
	two.SessionID = "s2-cleared"
	publishOn(s, "100", one, two)
	restart(s)
	// The agent's pane lives, and shows no agent for one sample.
	s.publish(sample.Snapshot{At: s.now(), Sessions: []sample.Session{one}, Panes: []sample.Pane{
		{ID: "%1", Socket: recSock, Server: "100", ServerStart: "1100"}, {ID: "%2", Socket: recSock, Server: "100", ServerStart: "1100"},
	}}, func(state.Doc) {})
	publishOn(s, "100", one, two)
	loseServer(s)
	one2, two2 := reopened(one, "%5", 201), reopened(two, "%6", 202)
	publishOn(s, "200", one2)
	// It waits for recover: its recorded folder names its owner.
	res = s.act(t.Context(), proto.Act{RecID: "message:sid:s2-cleared", Confirm: "y", Text: "again", From: "%5", FromKnown: true, FromPlaced: true})
	if !strings.HasPrefix(res.Note, "two waits for recover") {
		t.Fatalf("a send while it waits = %+v", res)
	}
	publishOn(s, "200", one2, two2)
	if got := chainInbox(s, two2); !slices.Equal(got, []string{"[from one %1] hi", "[from one %5] again"}) {
		t.Fatalf("two's inbox = %q", got)
	}
}

// TestALineFollowsItsSendersClear: the sender's chat was cleared while its
// line waited: the line still goes, and the new chat hears it did.
func TestALineFollowsItsSendersClear(t *testing.T) {
	s, one, two := rebootPair(t)
	two.Status, two.Busy = "busy", true
	publishOn(s, "100", one, two)
	res := s.act(t.Context(), proto.Act{RecID: "message:%2", Confirm: "y", Text: "hi", From: "%1", FromKnown: true, FromPlaced: true})
	if res.Err != "" {
		t.Fatalf("send = %+v", res)
	}
	one.SessionID = "s1-cleared"
	publishOn(s, "100", one, two)
	d := s.news(proto.News{Pane: "%2"})
	if !strings.Contains(d.text, "[from one %1] hi") {
		t.Fatalf("two heard %q", d.text)
	}
	s.heard(d)
	if got := chainInbox(s, one); len(got) != 1 || !strings.Contains(got[0], "two got your line") {
		t.Fatalf("one heard %q", got)
	}
}

// TestAFailedOwnerReadKeepsTheLine: an owner that cannot be read just then,
// of either side, is no refusal. The line waits, its sender hears nothing,
// and it goes once the owner can be read. A line of another sender passes it.
func TestAFailedOwnerReadKeepsTheLine(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "hook"} {
		for _, fails := range []string{"/src/%1", "/src/%2"} {
			t.Run(agent+" "+fails, func(t *testing.T) {
				mate := busyMate
				if agent == "codex" {
					mate.Agent = "codex"
				}
				h := ownerHost(t, mate, map[string]string{"%1": acmeAPI, "%2": acmeWeb, "%3": acmeWeb})
				h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "-", From: "%1"}) // only the owner links them
				if res := h.send(t, "%2", "one"); res.Err != "" {
					t.Fatalf("%+v", res)
				}
				if res := h.s.act(t.Context(), proto.Act{RecID: "message:%2", Confirm: "y", Text: "two", From: "%3", FromKnown: true, FromPlaced: true}); res.Err != "" {
					t.Fatalf("%+v", res)
				}
				h.s.Now = func() time.Time { return night0.Add(ownerFor) } // the owners are read again
				git, failing := h.s.Git, true
				h.s.Git = func(dir string, args ...string) (string, error) {
					if failing && dir == fails {
						return "", errors.New("timed out")
					}
					return git(dir, args...)
				}
				mate.Status, mate.Busy = "idle", false
				h.publish(mate)
				hears := func() string {
					if agent == "hook" {
						d := h.s.news(proto.News{Pane: "%2"})
						h.s.heard(d)
						return d.text
					}
					before := len(h.keys())
					h.s.deliverAtRest(night0)
					return strings.Join(typedLine(h.keys()[before:]), "\n")
				}
				got := hears()
				if strings.Contains(got, "] one") || strings.Contains(got, "] two") != (fails == "/src/%1") {
					t.Fatalf("while the owner cannot be read, mate heard %q", got)
				}
				if told := h.heardBy("s1"); len(told) != 0 {
					t.Fatalf("the sender heard %q", told)
				}
				failing = false
				h.s.mu.Lock()
				delete(h.s.sentAt, "%2") // the turn of the line that went is over
				h.s.mu.Unlock()
				if got := hears(); !strings.Contains(got, "[from peer-send %1] one") {
					t.Fatalf("once it can be read, mate heard %q", got)
				}
			})
		}
	}
}

// TestADefiniteOwnerAnswer: a folder in no repository, and a repository with
// no origin, have no owner. One that is gone, or a broken one, cannot tell.
func TestADefiniteOwnerAnswer(t *testing.T) {
	s := newTest(t, time.Hour)
	s.Git = nil
	noOrigin, broken := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "init", "-q", noOrigin).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: /none/such\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plain := t.TempDir()
	for dir, definite := range map[string]bool{plain: true, noOrigin: true, broken: false, filepath.Join(plain, "gone"): false, "": false} {
		if owner, err := s.repoOwner(dir); owner != "" || (err == nil) != definite {
			t.Errorf("%q: owner %q, %v; definite: %v", dir, owner, err, definite)
		}
	}
}

// TestALineOutlivesAFolder: a worktree is removed while its session runs,
// so its owner can never be read again. The line goes by the owner it was
// sent with, or its sender hears that it does not.
func TestALineOutlivesAFolder(t *testing.T) {
	for _, gone := range []string{"/src/%1", "/src/%2"} {
		for _, other := range []string{"", globex} {
			t.Run(gone+" "+other, func(t *testing.T) {
				remotes := map[string]string{"%1": acmeAPI, "%2": acmeWeb, "%3": acmeWeb}
				h := ownerHost(t, busyMate, remotes)
				h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "-", From: "%1"}) // only the owner links them
				if res := h.send(t, "%2", "one"); res.Err != "" {
					t.Fatalf("%+v", res)
				}
				h.s.Now = func() time.Time { return night0.Add(ownerFor) } // the owners are read again
				git := h.s.Git
				h.s.Git = func(dir string, args ...string) (string, error) {
					if dir == gone {
						return "", gitread.ErrNoRepo // and the folder is not on this disk
					}
					if other != "" {
						return other + "\n", nil
					}
					return git(dir, args...)
				}
				mate := busyMate
				mate.Status, mate.Busy = "idle", false
				h.publish(mate)
				h.s.deliverAtRest(night0)
				typed := len(h.keys()) > 0
				told := h.heardBy("s1")
				refused := slices.Contains(told, "mate did not get your line: you share no chain and no GitHub owner now")
				if h.lineWaits("s2") || typed != (other == "") || refused != (other != "") {
					t.Fatalf("typed %v, the sender heard %q, waits %v", typed, told, h.lineWaits("s2"))
				}
			})
		}
	}
}

// TestALineFollowsNoMoveToAGoneFolder: the owner a line was sent with counts
// for the folders it was sent between, not for one a session went to since.
func TestALineFollowsNoMoveToAGoneFolder(t *testing.T) {
	for _, moved := range []string{"%1", "%2"} {
		t.Run(moved, func(t *testing.T) {
			h := ownerHost(t, busyMate, map[string]string{"%1": acmeAPI, "%2": acmeWeb, "%3": acmeWeb})
			h.s.act(t.Context(), proto.Act{RecID: proto.ChainPrefix + "-", From: "%1"})
			if res := h.send(t, "%2", "one"); res.Err != "" {
				t.Fatalf("%+v", res)
			}
			git := h.s.Git
			h.s.Git = func(dir string, args ...string) (string, error) {
				if dir == "/src/gone" {
					return "", gitread.ErrNoRepo
				}
				return git(dir, args...)
			}
			h.cwds[moved] = "/src/gone"
			mate := busyMate
			mate.Status, mate.Busy = "idle", false
			h.publish(mate)
			h.s.deliverAtRest(night0)
			told := h.heardBy("s1")
			if len(h.keys()) > 0 || h.lineWaits("s2") || !slices.Contains(told, "mate did not get your line: you share no chain and no GitHub owner now") {
				t.Fatalf("typed %q, the sender heard %q, waits %v", h.keys(), told, h.lineWaits("s2"))
			}
		})
	}
}

// TestAnUnknownFolderHasNoOwner: it is not the service's own folder, nor one
// that is gone.
func TestAnUnknownFolderHasNoOwner(t *testing.T) {
	h := ownerHost(t, idleMate, map[string]string{"": acmeAPI})
	if owner, err := h.s.repoOwner(""); owner != "" || err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("owner %q, %v", owner, err)
	}
}
