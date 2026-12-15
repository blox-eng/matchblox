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

// chatRead takes the listed phone id and lets the session's own host read
// its transcript. A relay never receives a file path from the phone.
func (s *Service) chatRead(ctx context.Context, cl *client, device string, a proto.Act) proto.Result {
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
	return s.readSessionChat(ctx, sessions[at])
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
