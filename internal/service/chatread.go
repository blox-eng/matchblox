package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

// chatAct takes a listed phone id. The owning host resolves the current
// process and applies the same guards as the console.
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

	sessions, live := s.sessionsOn(host)
	if !live {
		return refuseText(host + " is not reachable now")
	}
	at := slices.IndexFunc(sessions, func(x sample.Session) bool { return sample.PhoneID(x) == a.ID })
	if at < 0 {
		return refuseText(sessionEnded)
	}
	if a.RecID == proto.ChatViewAct && viewOf(sessions[at].Agent, "") == "" {
		return refuseText("This session has no chat.")
	}
	modePane, mode := strings.CutPrefix(a.RecID, proto.ModePrefix)
	if mode && modePane != sessions[at].Pane {
		return refuseText(notOnList)
	}
	if mode && !said.IsMode(sessions[at].Agent, a.Text) {
		return refuseText("That is not a mode of " + sessions[at].Agent + ".")
	}
	// A pick of the running mode mid-turn only cancels a queued switch.
	if mode && said.Widens(a.Text) && a.Confirm != "y" &&
		(atRest(sessions[at]) || a.Text != s.runningMode(host, sessions[at])) {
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
		return links.Act(ctx, host, a, "", nil)
	}
	x := sessions[at]
	if x.Pane == "" || x.PID <= 0 {
		return refuseText(sessionEnded)
	}
	if mode {
		by := picker{phone: device}
		if cl.relay {
			by = picker{phone: a.Which, desk: cl}
		}
		return s.pickMode(ctx, x, a.Text, by)
	}
	switch a.RecID {
	case proto.ChatDestinationsAct:
		destinations := proto.ChatDestinations{Pane: x.Pane, Choices: []proto.ChatDestination{}}
		for _, agent := range s.startable() {
			if agent == x.Agent {
				continue
			}
			account, _ := s.switchAccount(agent)
			destinations.Choices = append(destinations.Choices, proto.ChatDestination{Agent: agent, Account: account})
		}
		s.mu.Lock()
		if report := s.cur.Ships; report != nil && x.SessionID != "" {
			for _, pr := range report.Ships {
				if pr.Session.Pane == x.Pane && pr.Session.ID == x.SessionID {
					destinations.PullRequests = append(destinations.PullRequests, proto.ChatPullRequest{
						Repo: pr.Repo, Number: pr.Number, Title: pr.Title, URL: pr.URL, Status: pr.Note, Failed: pr.Failed,
					})
				}
			}
		}
		s.mu.Unlock()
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
		if s.waitsOn(x.Pane, x) {
			return refuseText("Answer the session's prompt before handing off.")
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
