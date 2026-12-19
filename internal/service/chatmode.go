package service

import (
	"context"
	"time"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/panes"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

// modePresses is how many times a mode switch presses Shift+Tab before it
// gives up: the agent's cycle has at most five modes.
const modePresses = 5

// modeSettle is how long a switch waits after a press for the footer to
// show another mode.
var modeSettle = 500 * time.Millisecond

// switchMode presses Shift+Tab in x's pane until its footer shows mode,
// reading the pane after each press. It presses only while the footer
// names a mode: a menu in its place would take the key as an answer.
func (s *Service) switchMode(ctx context.Context, x sample.Session, mode string) proto.Result {
	unlock := s.holdPane(x.Pane)
	defer unlock()
	defer s.kickScreens(x.Pane)
	failed := refuseText("Couldn't switch to " + said.ModeLabel(mode) + ". Switch it in the terminal.")
	now := s.paneMode(x)
	for presses := 0; now != mode; presses++ {
		if now == "" || presses == modePresses {
			return failed
		}
		res := s.Actions.Do(ctx, advice.Action{Label: "mode", Steps: [][]string{panes.Keys(x.Pane, "BTab")},
			Guards: []advice.Guard{{PID: x.PID, StartTicks: x.Start}}}, "")
		if res.Err != "" {
			return res
		}
		now = s.awaitMode(ctx, x, now)
	}
	return proto.Result{}
}

// paneMode is the mode x's pane shows now, or "".
func (s *Service) paneMode(x sample.Session) string {
	screen, ok := s.liveScreen(x.Pane)
	if !ok {
		return ""
	}
	return said.Mode(screen, x.Agent)
}

// awaitMode reads x's pane until its footer shows a mode other than was,
// for up to modeSettle, and gives the mode it shows then.
func (s *Service) awaitMode(ctx context.Context, x sample.Session, was string) string {
	deadline := time.Now().Add(modeSettle)
	for {
		now := s.paneMode(x)
		if now != was || !time.Now().Before(deadline) {
			return now
		}
		select {
		case <-ctx.Done():
			return now
		case <-time.After(20 * time.Millisecond):
		}
	}
}
