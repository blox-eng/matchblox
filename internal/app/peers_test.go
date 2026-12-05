package app

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/history"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
)

// peered is a console on a home host with one peer, ws-1, whose link the
// service says is live; ws is what the service carries to ws-1.
func peered() (m Model, home, ws *fakeConn) {
	home = newFake()
	m = New(Options{NoMotion: true, Conn: home, Peers: []Peer{{Host: "ws-1"}}})
	next, _ := m.Update(hostsMsg{Hosts: []proto.HostLink{{Name: "ws-1", Status: "live"}}})
	return next.(Model), home, home.peerView("ws-1")
}

func TestPeerStateIsKept(t *testing.T) {
	m, _, _ := peered()
	st := fixtureState()
	st.History = &history.Series{}
	next, cmd := m.Update(linkState("ws-1", st))
	if cmd == nil {
		t.Fatal("the peer's next message is not read")
	}
	nm := next.(Model)
	p := nm.peers[0]
	if !p.have || p.at.IsZero() || len(p.st.Sessions) != len(st.Sessions) || len(st.Sessions) == 0 {
		t.Fatalf("the peer's state was not kept: have %v, at %v, %d sessions", p.have, p.at, len(p.st.Sessions))
	}
	if nm.have || len(nm.homeAll.sessions) != 0 || len(nm.hist.Points) != 0 {
		t.Fatal("a peer's state changed the home host's")
	}
	if len(nm.all.sessions) != len(st.Sessions) || nm.all.sessions[0].Host != "ws-1" {
		t.Fatal("the peer's sessions did not join the list")
	}
	later := fixtureState() // History, Found and Used come in the first state only
	next, _ = next.Update(linkState("ws-1", later))
	if next.(Model).peers[0].st.History == nil {
		t.Fatal("a later state dropped the history of the first")
	}
}

func TestPeerLostWaitsForTheServicesRedial(t *testing.T) {
	m, home, _ := peered()
	next, _ := m.Update(linkLost("ws-1", io.EOF))
	nm := next.(Model)
	p := nm.peers[0]
	if !p.lost || !p.redialing || p.backoff != 250*time.Millisecond {
		t.Fatalf("lost %v, redialing %v, backoff %v; want lost, redialing, 250ms", p.lost, p.redialing, p.backoff)
	}
	if home.closed || nm.lost || nm.redialing {
		t.Fatal("a lost peer took the home host down")
	}
	if nm.flash != "" {
		t.Fatalf("flash %q at the loss: a short one must not show", nm.flash)
	}
	nm.peers[0].at, nm.peers[0].have = nm.now().Add(-staleAfter), true
	if want := "ws-1: connection lost. Tries again in 250ms."; nm.lostLine() != want {
		t.Fatalf("once stale the key line is %q, want %q", nm.lostLine(), want)
	}
	again, _ := nm.Update(linkLost("ws-1", io.EOF))
	if a := again.(Model); a.peers[0].lost != true || saidNow(a) != saidNow(nm) {
		t.Fatal("the same loss said again was taken for a second one")
	}
	back, _ := nm.Update(linkState("ws-1", fixtureState()))
	if b := back.(Model); b.peers[0].lost || !b.peers[0].up || saidNow(b) != "ws-1: connected again" {
		t.Fatalf("back: lost %v, up %v, toast %q", b.peers[0].lost, b.peers[0].up, saidNow(b))
	}
	if acts := home.acts(); len(acts) != 0 {
		t.Fatalf("the console sent %v: the service redials, not the console", recIDs(acts))
	}
}

func TestPeerBlockedStopsRedial(t *testing.T) {
	m, _, _ := peered()
	err := fmt.Errorf("ws-1: %w", remote.ErrNotConnected)
	next, _ := m.Update(linkLost("ws-1", err))
	if p := next.(Model).peers[0]; !errors.Is(p.blocked, remote.ErrNotConnected) || !p.lost || p.redialing {
		t.Fatalf("blocked %v, lost %v, redialing %v; want blocked and lost, no redial", p.blocked, p.lost, p.redialing)
	}
}

func TestPeerDialErrStartsLost(t *testing.T) {
	err := fmt.Errorf("ws-1: %w", remote.ErrNotInstalled)
	m := New(Options{NoMotion: true, Conn: newFake(), Peers: []Peer{{Host: "ws-1"}}})
	next, _ := m.Update(linkLost("ws-1", err))
	if p := next.(Model).peers[0]; !p.lost || !errors.Is(p.blocked, remote.ErrNotInstalled) {
		t.Fatalf("a peer whose dial failed starts lost %v, blocked %v", p.lost, p.blocked)
	}
}

func TestPeerResultIsHandledAsHomeResult(t *testing.T) {
	m, home, _ := peered()
	cmd := m.sendPeer(0, proto.Act{RecID: "answer:%12", Text: "yes"})
	if cmd() != nil || len(actsTo(home, "ws-1")) != 1 || len(actsTo(home, "")) != 0 {
		t.Fatal("the act did not go home for ws-1")
	}
	id := home.sent[0].ID
	next, cmd := m.Update(resultMsg{ActID: id, Err: "no such pane"})
	nm := next.(Model)
	if len(nm.peers[0].acts) != 0 || !strings.Contains(nm.flash, "no such pane") {
		t.Fatalf("the peer's result did not end its act: in flight %v, flash %q", nm.peers[0].acts, nm.flash)
	}
	if cmd == nil {
		t.Fatal("the next message is not read")
	}
}

func TestResultOfAnActLostWithItsPeer(t *testing.T) {
	m, home, _ := peered()
	_ = m.sendPeer(0, proto.Act{RecID: "answer:%12", Text: "yes"})()
	next, _ := m.Update(linkLost("ws-1", io.EOF))
	nm := next.(Model)
	if want := "ws-1: 1 act has no answer"; saidNow(nm) != want || strings.Contains(keyLineOf(nm), want) {
		t.Fatalf("toast %q, key line %q; want the toast %q alone", saidNow(nm), keyLineOf(nm), want)
	}
	if len(nm.peers[0].acts) != 0 {
		t.Fatal("the lost acts are still in flight")
	}
	nm = upd(t, nm, linkState("ws-1", fixtureState()))
	flash := nm.flash
	next, cmd := nm.Update(resultMsg{ActID: home.sent[0].ID, Err: "late"})
	nm = next.(Model)
	if saidNow(nm) != "ws-1: 1 act has no answer" || nm.flash != flash {
		t.Fatalf("a result after the relink was taken for the lost act: toast %q, flash %q", saidNow(nm), nm.flash)
	}
	if cmd == nil {
		t.Fatal("the next message is not read")
	}
}

// TestPeerBlockedClearsItsFlash: a blocked peer is its row: the flash it
// set goes, and its acts in flight say they have no answer.
func TestPeerBlockedClearsItsFlash(t *testing.T) {
	m, _, _ := peered()
	_ = m.sendPeer(0, proto.Act{RecID: "answer:%12", Text: "yes"})()
	m.flash = "ws-1: connected again"
	err := fmt.Errorf("ws-1: %w", remote.ErrHostKeyChanged)
	next, _ := m.Update(linkLost("ws-1", err))
	nm := next.(Model)
	if nm.flash != "" || len(nm.peers[0].acts) != 0 || saidNow(nm) != "ws-1: 1 act has no answer" {
		t.Fatalf("flash %q, in flight %v, toast %q; want no flash, no act, the toast", nm.flash, nm.peers[0].acts, saidNow(nm))
	}
}

// A reconcile keeps each link's own reason: the peers before it move, and
// the new one starts blocked, as the service said of it before it joined.
func TestReconciledPeerKeepsItsDialErr(t *testing.T) {
	err := fmt.Errorf("gpu-1: %w", remote.ErrNotInstalled)
	m := New(Options{NoMotion: true, Conn: newFake(), Peers: []Peer{{Host: "ws-1"}}})
	m = upd(t, m, linkLost("gpu-1", err)) // no peer yet: kept
	m, _ = m.reconcile([]Peer{{Host: "gpu-1"}, {Host: "ws-1"}})
	if len(m.peers) != 2 || m.peers[0].host != "gpu-1" {
		t.Fatalf("peers %+v", m.peers)
	}
	if p := m.peers[0]; !p.lost || !errors.Is(p.blocked, remote.ErrNotInstalled) {
		t.Fatalf("gpu-1 starts lost %v, blocked %v", p.lost, p.blocked)
	}
}

// TestTryAgainDialsAReconciledPeer: ⏎ try again on a changed host key asks
// the service to dial it again, and its live link clears the row.
func TestTryAgainDialsAReconciledPeer(t *testing.T) {
	home := newFake()
	m := New(Options{NoMotion: true, Conn: home})
	m, _ = m.reconcile([]Peer{{Host: "ws-1"}})
	err := fmt.Errorf("ws-1: %w", remote.ErrHostKeyChanged)
	next, _ := m.Update(linkLost("ws-1", err))
	next, cmd := next.(Model).peerTryAgain(0)
	if cmd == nil {
		t.Fatal("try again sent nothing")
	}
	drain(cmd)
	if got := actsTo(home, ""); len(got) != 1 || got[0].RecID != "redial:ws-1" {
		t.Fatalf("home got %+v, want redial:ws-1", got)
	}
	next, _ = next.Update(linkState("ws-1", fixtureState()))
	if p := next.(Model).peers[0]; !p.up || p.redialing || p.blocked != nil {
		t.Fatalf("after try again: up %v, redialing %v, blocked %v; want the live link", p.up, p.redialing, p.blocked)
	}
}

// TestTryAgainWithNoRedialKeepsTheRow: with no service to ask, a peer keeps
// its blocked row, and the flash says so.
func TestTryAgainWithNoRedialKeepsTheRow(t *testing.T) {
	m, home, _ := peered()
	err := fmt.Errorf("ws-1: %w", remote.ErrHostKeyChanged)
	next, _ := m.Update(linkLost("ws-1", err))
	nm := next.(Model)
	nm.lost = true // the service itself is gone
	next, cmd := nm.peerTryAgain(0)
	nm = next.(Model)
	drain(cmd)
	if len(home.acts()) != 0 || len(nm.blockedHosts()) != 1 {
		t.Fatalf("sent %v, blocked rows %+v; want the row kept and no redial", recIDs(home.acts()), nm.blockedHosts())
	}
	if want := "ws-1 cannot try again from this console"; nm.flash != want {
		t.Fatalf("flash %q, want %q", nm.flash, want)
	}
}

// TestMismatchedPeerTakesNoActs: the console sends nothing to a peer of
// another version; its row says the fix.
func TestMismatchedPeerTakesNoActs(t *testing.T) {
	m, home, _ := peered()
	nm := upd(t, m, linkHello("ws-1", proto.Hello{Version: proto.Version + 1}))
	why := nm.refusal("ws-1")
	if !nm.peers[0].mismatch || why == "" {
		t.Fatalf("mismatch %v, refusal %q", nm.peers[0].mismatch, why)
	}
	next, cmd := nm.confirm(action{label: "kill", rec: "kill:%2", host: "ws-1", steps: [][]string{{"tmux", "kill-pane", "-t", "%2"}}})
	cmdMsgs(cmd)
	if acts := actsTo(home, "ws-1"); len(acts) != 0 || saidNow(next.(Model)) != why {
		t.Fatalf("sent %v to ws-1, said %q; want nothing sent and %q", recIDs(acts), saidNow(next.(Model)), why)
	}
}

// TestUntickEndsTheBatchOfItsHost: a host unticked while its removals run
// counts them failed, so the batch still ends with its summary.
func TestUntickEndsTheBatchOfItsHost(t *testing.T) {
	m, _, _ := peered()
	m.peers[0].acts = []string{"a7"}
	m.batch = &batch{ids: map[string]bool{"a7": true}}
	m, _ = m.reconcile(nil)
	if m.batch != nil || m.flash != "removed 0, failed 1: ws-1: connection lost" {
		t.Fatalf("batch %v, flash %q: the batch waits on a host that is gone", m.batch, m.flash)
	}
}

// TestPeerSilentAfterReconnectShowsItsRow: a peer that comes back but
// sends no state says it does not answer, as on its first link.
func TestPeerSilentAfterReconnectShowsItsRow(t *testing.T) {
	m, _, _ := peered()
	m = upd(t, m, linkState("ws-1", hostState(sess(2, "tl", "%2", nil))))
	m = upd(t, m, linkLost("ws-1", io.EOF))
	m = upd(t, m, hostsMsg{Hosts: []proto.HostLink{{Name: "ws-1", Status: "live"}}})
	m = upd(t, m, peerMsg{host: "ws-1", epoch: m.peers[0].epoch, msg: silentMsg{}})
	if hs := m.blockedHosts(); len(hs) != 1 || !hs[0].silent {
		t.Fatalf("blocked rows %+v: the silent peer has no row", hs)
	}
}

// TestBlockedPeerIgnoresALateLoss: the service lost after a peer was
// blocked leaves the row as it is: it waits for the builder.
func TestBlockedPeerIgnoresALateLoss(t *testing.T) {
	m, home, _ := peered()
	m = upd(t, m, linkLost("ws-1", fmt.Errorf("ws-1: %w", remote.ErrNotInstalled)))
	next, _ := m.Update(lostMsg{err: io.ErrClosedPipe, conn: home})
	if p := next.(Model).peers[0]; p.redialing || !errors.Is(p.blocked, remote.ErrNotInstalled) {
		t.Fatalf("redialing %v, blocked %v: a late loss changed a blocked peer", p.redialing, p.blocked)
	}
}

// TestLostPeerWaitingToDialIsNotSilent: the silence tick of the link just
// lost makes no row while the service dials it again.
func TestLostPeerWaitingToDialIsNotSilent(t *testing.T) {
	m, _, _ := peered()
	epoch := m.peers[0].epoch
	m = upd(t, m, linkLost("ws-1", io.EOF))
	m = upd(t, m, peerMsg{host: "ws-1", epoch: epoch, msg: silentMsg{}})
	if hs := m.blockedHosts(); len(hs) != 0 {
		t.Fatalf("blocked rows %+v: a peer that redials says it does not answer", hs)
	}
}
