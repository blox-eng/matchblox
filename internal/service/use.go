package service

import (
	"bytes"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/engage"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

// useKey is the session the record counts use for: its id, else its pane.
func useKey(x sample.Session) string {
	if x.SessionID != "" {
		return x.SessionID
	}
	return x.Pane
}

// useIn counts w of the person's use for the session in pane, if it lists
// one.
func (s *Service) useIn(pane string, w float64) {
	if s.Use == nil || pane == "" {
		return
	}
	if x, ok := s.sessionAt(pane); ok {
		s.Use.Add(useKey(x), w, s.now())
	}
}

// usedBy counts an act that typed into a session as the person's send: one
// the person took here, at a console or a phone, or one a desk marked as
// theirs and relayed here. An agent's send, a refused act, or an act this
// machine only relays on counts nothing.
func (s *Service) usedBy(a proto.Act, res proto.Result, fromDesk bool) {
	if res.Err != "" || a.Host != "" || !typesInto(a) {
		return
	}
	if strings.HasPrefix(a.RecID, proto.KeysPrefix) && a.Text == "" {
		return // it asks when keys were seen; it types nothing
	}
	if !a.Console && a.Phone == "" && (!fromDesk || !a.Person) {
		return
	}
	s.useIn(paneOfAct(a), engage.Send)
}

// paneOfAct is the pane an act that types names.
func paneOfAct(a proto.Act) string {
	if pane := typedPane(a.RecID); pane != "" {
		return pane
	}
	if pane, ok := isSend(a); ok {
		return pane
	}
	pane, _ := strings.CutPrefix(a.RecID, proto.KeysPrefix)
	return pane
}

// streamed counts a phone's keys in a stream on a session: a Return is a
// send, other keys an active minute.
func (s *Service) streamed(key string, data []byte) {
	if s.Use == nil || key == "" {
		return
	}
	if bytes.ContainsRune(data, '\r') {
		s.Use.Add(key, engage.Send, s.now())
		return
	}
	s.Use.Active(key, s.now())
}

// useLocked counts the minutes the person's terminals spend in each
// session, and sets each session's published use. The stoker's own agent
// is no session of the person's. Hold s.mu.
func (s *Service) useLocked(active []string) {
	now := s.now()
	var keys []string
	var at []int
	for i, x := range s.cur.Sessions {
		if s.onStokerServer(x.Pane) {
			continue
		}
		k := useKey(x)
		if k == "" {
			continue
		}
		for _, p := range active {
			if p == x.Pane {
				s.Use.Active(k, now)
				break
			}
		}
		keys = append(keys, k)
		at = append(at, i)
	}
	s.Use.Prune(keys, now)
	pub := s.Use.Published(keys, now)
	for j, i := range at {
		s.cur.Sessions[i].Use = pub[j]
	}
	if err := s.Use.Save(now); err != nil {
		s.cur.Errors = append(s.cur.Errors, "engage: "+err.Error())
	}
}

// activePanes are the panes the person took a key in this last minute,
// read before the lock: it runs tmux.
func (s *Service) activePanes() []string {
	if s.Use == nil {
		return nil
	}
	return s.mux().ActivePanes(s.now().Add(-time.Minute))
}
