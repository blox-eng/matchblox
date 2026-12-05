package main

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/remote"
)

// answerRequest is the one line a phone sends to `matchblox push answer`:
// the sealed answer its notification carried, with the pick it took. N 0
// is Esc, whose Text is empty. Host names the machine of a wait this
// machine relays; "" for its own.
type answerRequest struct {
	Ticket string `json:"ticket"`
	Pane   string `json:"pane"`
	PID    int    `json:"pid"`
	Start  uint64 `json:"start"`
	N      int    `json:"n"`
	Text   string `json:"text"`
	Sign   string `json:"sign"`
	Host   string `json:"host,omitempty"`
}

// act is the choose act of r, or false when r does not read as a pick.
func (r answerRequest) act() (proto.Act, bool) {
	key := strconv.Itoa(r.N)
	if r.N == 0 {
		key = "Escape"
	}
	if r.Ticket == "" || r.Sign == "" || !remote.PaneID(r.Pane) || r.N < 0 || r.N > 9 ||
		strings.ContainsRune(r.Text, 0) || strings.ContainsRune(r.Sign, 0) || (r.Host != "" && !remote.ValidHost(r.Host)) {
		return proto.Act{}, false
	}
	return proto.Act{RecID: proto.ChoosePrefix + r.Pane, Ticket: r.Ticket, PID: r.PID, Start: r.Start,
		Text: key + "\x00" + r.Text + "\x00" + r.Sign, Host: r.Host}, true
}

// answerMain reads one bounded request line from the phone whose device
// line has the id id, and sends its pick to the service at path as that
// phone. The reply is {"ok":true} or the service's refusal. It never echoes
// the request, which holds the ticket.
func answerMain(path string, in io.Reader, out io.Writer, id string) error {
	line, ok := requestLine(in)
	if !ok {
		return refuseLine(out, "too slow")
	}
	var req answerRequest
	if len(line) > maxRegisterRequest || json.Unmarshal([]byte(line), &req) != nil {
		return refuseLine(out, "bad request")
	}
	a, ok := req.act()
	if !ok {
		return refuseLine(out, "bad request")
	}
	res, err := doActAs(path, proto.Hello{Version: proto.Version, Binary: version, Client: proto.ClientPhone, Device: id}, a, actWait, nil)
	switch {
	case err != nil:
		return refuseLine(out, err.Error())
	case res.Err != "":
		return refuseLine(out, res.Err)
	}
	return replyLine(out, struct {
		OK bool `json:"ok"`
	}{true})
}
