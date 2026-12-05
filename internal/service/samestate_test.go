package service

import (
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/state"
)

// A kick that changes nothing sends a console and a desk's link nothing:
// each phone act and each link's change kicked every client, and each got
// the whole state again (owner, 2026-12-05: the lag). A change still goes
// on the next kick.
func TestAKickWithNoChangeSendsNoState(t *testing.T) {
	s, _ := lifeTest(t)
	for _, cl := range []*client{{console: true}, {console: true, relay: true, reviews: true}} {
		if _, ok := s.stateFor(cl); !ok {
			t.Fatalf("relay %v: the first state did not go", cl.relay)
		}
		if st, ok := s.stateFor(cl); ok {
			t.Fatalf("relay %v: nothing changed, and the state went again: %d sessions", cl.relay, len(st.Sessions))
		}
		snap := lifeSnap(true) // work starts
		s.publish(snap, func(state.Doc) {})
		st, ok := s.stateFor(cl)
		if !ok || !st.Sessions[0].Busy {
			t.Fatalf("relay %v: the change did not go: %v", cl.relay, ok)
		}
		if _, ok := s.stateFor(cl); ok {
			t.Fatalf("relay %v: the change went twice", cl.relay)
		}
		s.publish(lifeSnap(false), func(state.Doc) {})
	}
}

// Over the wire: kicks with no change send no snapshot, so the next one
// a console and a desk's link read is the change.
func TestAConsoleAndALinkHearOnlyAChange(t *testing.T) {
	for _, relay := range []bool{false, true} {
		s, _ := lifeTest(t)
		c := helloConn(t, s, 0, proto.Hello{Version: proto.Version, Client: proto.ClientConsole, Relay: relay})
		snapshot(t, c)
		s.broadcast()
		time.Sleep(50 * time.Millisecond) // the kick is read: a state it sent would come first
		s.broadcast()
		time.Sleep(50 * time.Millisecond)
		s.publish(lifeSnap(true), func(state.Doc) {})
		s.broadcast()
		if st := snapshot(t, c); !st.Sessions[0].Busy {
			t.Fatalf("relay %v: a kick with no change sent the state again", relay)
		}
	}
}
