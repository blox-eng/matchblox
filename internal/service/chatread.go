package service

import (
	"context"
	"encoding/json"
	"os"
	"slices"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
)

const chatReadBytes = 512 << 10
const chatReadMessages = 24

// chatAct takes a listed phone id. The owning host resolves the current
// process and applies the same guards as the console.
func (s *Service) chatAct(ctx context.Context, cl *client, device string, a proto.Act) proto.Result {
	host := s.hostOf(a.Host)
	switch {
	case cl.relay:
		if !a.Person || host != "" {
			return refuseText(notOnList)
		}
	case cl.phone:
		if device == "" || !s.pairedPhone(device) {
			return refuseText(notPaired)
		}
		if !s.wasListed(host, a.ID) {
			return refuseText(notOnList)
		}
	default:
		return refuseText(notOnList)
	}

	sessions, live := s.sessionsOn(host)
	if !live {
		return refuseText(host + " is not reachable now")
	}
	at := slices.IndexFunc(sessions, func(x sample.Session) bool { return sample.PhoneID(x) == a.ID })
	if at < 0 {
		return refuseText(sessionEnded)
	}
	if host != "" {
		s.mu.Lock()
		links := s.links
		s.mu.Unlock()
		if links == nil {
			return refuseText(host + " is not reachable now")
		}
		a.Phone = device
		return links.Act(ctx, host, a, "", nil)
	}
	x := sessions[at]
	if a.RecID == proto.ChatReadAct {
		return s.readSessionChat(ctx, x)
	}
	if x.Pane == "" || x.PID <= 0 {
		return refuseText(sessionEnded)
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
	default:
		return refuseText("unknown action")
	}
}

func (s *Service) readSessionChat(ctx context.Context, x sample.Session) proto.Result {
	if x.Agent != "claude" && x.Agent != "codex" {
		return refuseText("This agent's transcript is unavailable")
	}
	if x.Transcript == "" {
		return refuseText("This session has no transcript yet")
	}
	// The sampler names the file. Check its type before opening it so a
	// missing file or a named pipe does not hold a request open.
	st, err := os.Stat(x.Transcript)
	if err != nil || !st.Mode().IsRegular() {
		return refuseText("The host could not read this transcript")
	}
	f, err := os.Open(x.Transcript)
	if err != nil {
		return refuseText("The host could not read this transcript")
	}
	defer f.Close()
	st, err = f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return refuseText("The host could not read this transcript")
	}
	turns, err := readTurns(ctx, f, st.Size(), 0, chatReadBytes)
	if err != nil {
		return refuseText("The host could not read this transcript")
	}
	if now, ok := s.sessionAt(x.Pane); !ok || sample.PhoneID(now) != sample.PhoneID(x) || now.Transcript != x.Transcript {
		return refuseText(sessionEnded)
	}
	read := proto.ChatRead{
		Agent:     x.Agent,
		Messages:  make([]proto.ChatMessage, 0, min(len(turns), chatReadMessages)),
		Truncated: st.Size() > chatReadBytes || len(turns) > chatReadMessages,
	}
	for _, turn := range turns[max(0, len(turns)-chatReadMessages):] {
		if turn.role != gapRole {
			read.Messages = append(read.Messages, proto.ChatMessage{Role: turn.role, Text: turn.text})
		}
	}
	body, err := json.Marshal(read)
	if err != nil {
		return refuseText("The host could not send this transcript")
	}
	return proto.Result{Body: body}
}
