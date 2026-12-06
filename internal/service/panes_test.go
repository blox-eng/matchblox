package service

import (
	"errors"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

func listed(t *testing.T, sessions ...sample.Session) *Service {
	t.Helper()
	s := newTest(t, time.Hour)
	s.mu.Lock()
	s.cur.Sessions = sessions
	s.mu.Unlock()
	var p proto.PhoneState
	for _, x := range sessions {
		p.Sessions = append(p.Sessions, proto.PhoneSession{ID: sample.PhoneID(x)})
	}
	s.noteListed(p) // a phone was sent them
	return s
}

func TestPaneOfPhoneIDRefusesWhatIsNotListed(t *testing.T) {
	s := listed(t,
		sample.Session{Name: "api", Pane: "%3", PID: 41},
		sample.Session{Name: "web", Pane: "%5", PID: 52})

	shell := sample.PhoneID(sample.Session{Pane: "%0", PID: 7})
	otherComputer := sample.PhoneID(sample.Session{Pane: "%3", PID: 99, Start: 4})
	for _, id := range []string{shell, otherComputer} {
		if got, err := s.paneOfPhoneID(id); !errors.Is(err, errNotListed) {
			t.Errorf("paneOfPhoneID(%q) = %+v, %v; want errNotListed", id, got, err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range []string{"%3", "ABCDEF012345"} {
		done := make(chan error, 1)
		go func() {
			_, err := s.paneOfPhoneID(id)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, errNotListed) {
				t.Errorf("paneOfPhoneID(%q) = %v; want errNotListed", id, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("paneOfPhoneID(%q) waited for the doc: a malformed id must be refused before any lookup", id)
		}
	}
}

func TestPaneOfPhoneIDFindsEverySession(t *testing.T) {
	api := sample.Session{Name: "api", Pane: "%3", PID: 41, Number: 0}
	web := sample.Session{Name: "web", Pane: "%5", PID: 52, Number: 12}
	fresh := sample.Session{Name: "fresh", Pane: "%7", PID: 63}
	outside := sample.Session{Name: "outside", PID: 74}
	s := listed(t, api, web, fresh, outside)

	for _, want := range []sample.Session{api, web, fresh} {
		got, err := s.paneOfPhoneID(sample.PhoneID(want))
		if err != nil || got.Pane != want.Pane {
			t.Errorf("paneOfPhoneID(%s) = %q, %v; want %q", want.Name, got.Pane, err, want.Pane)
		}
	}
	if _, err := s.paneOfPhoneID(sample.PhoneID(outside)); !errors.Is(err, errOutsideTmux) {
		t.Errorf("paneOfPhoneID(outside) = %v; want errOutsideTmux", err)
	}
}
