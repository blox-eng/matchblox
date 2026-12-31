package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
)

// chatAct takes a listed phone id. The owning host resolves the current
// process and applies the same guards as the console. The id of a hand
// off's record names the session in its pane; an act on the record itself
// needs no agent there.
func (s *Service) chatAct(ctx context.Context, cl *client, device string, a proto.Act) proto.Result {
	host := s.hostOf(a.Host)
	switch {
	case cl.relay:
		if !a.Person || host != "" {
			return refuseText(notOnList)
		}
		if a.RecID == proto.ModeRevokedAct {
			s.endPicks(nil, a.Text, phoneGone)
			return proto.Result{}
		}
	case cl.phone:
		if a.RecID == proto.ModeRevokedAct {
			return refuseText(notOnList)
		}
		if device == "" || !s.pairedPhone(device) {
			return refuseText(notPaired)
		}
		if !s.wasListed(host, a.ID) {
			return refuseText(notOnList)
		}
	default:
		return refuseText(notOnList)
	}
	if a.RecID == proto.ChatViewAct && a.Text != proto.ViewChat && a.Text != proto.ViewTerminal {
		return refuseText("The view is chat or terminal.")
	}

	// The record's own host answers for it.
	ofRecord := a.RecID == proto.ChatHandoffCancelAct || a.RecID == proto.ChatRestartAct || a.RecID == proto.ChatRetryAct
	switch {
	case !ofRecord || host != "":
	case a.RecID == proto.ChatRestartAct:
		return s.restartHandoff(ctx, a.ID)
	case a.RecID == proto.ChatRetryAct:
		return s.retryHandoff(ctx, a.ID)
	default:
		return s.cancelHandoff(a.ID)
	}

	sessions, live := s.sessionsOn(host)
	if !live {
		return refuseText(host + " is not reachable now")
	}
	x, ok := rowSession(s.handoffsOn(host), sessions, a.ID)
	if !ok && !ofRecord {
		return refuseText(sessionEnded)
	}
	if a.RecID == proto.ChatViewAct && viewOf(x.Agent, "") == "" {
		return refuseText("This session has no chat.")
	}
	modePane, mode := strings.CutPrefix(a.RecID, proto.ModePrefix)
	if mode && modePane != x.Pane {
		return refuseText(notOnList)
	}
	if mode && !said.IsMode(x.Agent, a.Text) {
		return refuseText("That is not a mode of " + x.Agent + ".")
	}
	// A pick of the running mode mid-turn only cancels a queued switch.
	if mode && said.Widens(a.Text) && a.Confirm != "y" &&
		(atRest(x) || a.Text != s.runningMode(host, x)) {
		return refuseText("Runs without asking. Confirm to switch.")
	}
	if host != "" {
		s.mu.Lock()
		links := s.links
		s.mu.Unlock()
		if links == nil {
			return refuseText(host + " is not reachable now")
		}
		a.Phone = device
		if mode {
			return s.pickFar(ctx, links, host, device, a)
		}
		var h proto.ChatHandoff
		if a.RecID == proto.ChatHandoffAct && json.Unmarshal([]byte(a.Text), &h) == nil && h.When != "" {
			// Its record ends with the phone's pairing, as a mode pick does:
			// the host has only this desk's word for it.
			a.Which = device
			s.keepFarPhone(farPhone{host, device})
			defer s.keepFarPhone(farPhone{host, device})
			// The act goes on when the phone's connection ends, as a mode
			// pick does: the phone is kept again only after the host's
			// answer. An older host answers when its switch is over.
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), proto.RefreshLimit+time.Minute)
			defer cancel()
			res := links.Act(ctx, host, a, "", nil)
			// The answer gives the phone the record's id: its next act may
			// name it before a list of that host does.
			var record struct {
				ID string `json:"id"`
			}
			if res.Err == "" && json.Unmarshal(res.Body, &record) == nil && proto.IsPhoneID(record.ID) {
				s.listNow(host, record.ID)
			}
			return res
		}
		if st := s.stateOn(host); a.RecID == proto.ChatDestinationsAct && a.Text == proto.ChatFull && st != nil {
			return s.withShip(links.Act(ctx, host, a, "", nil), host, x, st)
		}
		return links.Act(ctx, host, a, "", nil)
	}
	if x.Pane == "" || x.PID <= 0 {
		return refuseText(sessionEnded)
	}
	by := picker{phone: device}
	if cl.relay {
		by = picker{phone: a.Which, desk: cl}
	}
	if mode {
		return s.pickMode(ctx, x, a.Text, by)
	}
	switch a.RecID {
	case proto.ChatDestinationsAct:
		full := a.Text == proto.ChatFull
		destinations := s.destinations(x, full)
		if full {
			destinations.Change, destinations.ChangeError = s.changeOf(ctx, x)
		}
		s.mu.Lock()
		if report := s.cur.Ships; report != nil && x.SessionID != "" {
			for _, pr := range report.Ships {
				if pr.Session.Pane == x.Pane && pr.Session.ID == x.SessionID {
					destinations.PullRequests = append(destinations.PullRequests, proto.ChatPullRequest{
						Repo: pr.Repo, Number: pr.Number, Title: pr.Title, URL: pr.URL, Status: pr.Note, Failed: pr.Failed, FailedLink: pr.FailedLink,
					})
				}
			}
		}
		var all []ships.Ship
		if s.cur.Ships != nil {
			all = s.cur.Ships.Ships
		}
		s.mu.Unlock()
		if full {
			destinations.Ship = s.chatShip(s.hostName(), x, all)
		}
		body, err := json.Marshal(destinations)
		if err != nil {
			return refuse(err)
		}
		return proto.Result{Body: body}
	case proto.ChatSendAct:
		result := s.act(ctx, proto.Act{
			RecID: "message:" + x.Pane, Text: a.Text, Confirm: a.Confirm,
			PID: x.PID, Start: x.Start, FromPlaced: true, Console: true,
		})
		if result.Err == "" && len(result.Ran) < 2 {
			return refuseText("The message was not submitted. Check the session before retrying.")
		}
		return result
	case proto.ChatHandoffAct:
		// An app of today names no time: its act answers when the switch is over.
		var h proto.ChatHandoff
		if err := json.Unmarshal([]byte(a.Text), &h); err == nil && h.When != "" {
			return s.startHandoff(ctx, x, h, by)
		}
		if s.waitsOn(x.Pane, x) {
			return refuseText(handoffAsks)
		}
		var destination proto.ChatDestination
		if err := json.Unmarshal([]byte(a.Text), &destination); err != nil || destination.Agent == "" || destination.Account == "" {
			return refuseText("Choose a destination agent and account.")
		}
		switchBody, err := json.Marshal(proto.SwitchAgent{
			Agent: destination.Agent, Account: destination.Account, Handoff: proto.DefaultHandoff,
			ExpectedPID: x.PID, ExpectedStart: x.Start,
		})
		if err != nil {
			return refuse(err)
		}
		return s.switchAgent(ctx, x.Pane, proto.Act{
			Text: string(switchBody), Confirm: a.Confirm, FromPlaced: true, Console: true,
		})
	case proto.ChatViewAct:
		return s.keepView(x, a.Text)
	default:
		return refuseText("unknown action")
	}
}

// keepView keeps the builder's view on x's seat and shows it at once.
func (s *Service) keepView(x sample.Session, view string) proto.Result {
	s.mu.Lock()
	if s.Segments == nil || !s.Segments.SetView(x.Pane, x.PID, view) {
		s.mu.Unlock()
		return refuseText("This machine keeps no record of the session, so it cannot keep its view.")
	}
	if s.seatViews == nil {
		s.seatViews = map[seatKey]string{}
	}
	s.seatViews[seatKey{x.Pane, x.PID}] = view
	s.applySeatsLocked()
	err := s.Segments.Save()
	if err != nil {
		s.cur.Errors = append(s.cur.Errors, "segments: "+err.Error())
	}
	s.mu.Unlock()
	s.broadcast()
	return proto.Result{}
}
