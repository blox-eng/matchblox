package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
)

func TestPhoneChatTextUsesTheListedProcessAndGuardsQuestions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	desk, box, question := ember(), flint(), ash()
	question.Permits = true
	rig := newPhoneRig(t, []sample.Session{desk, question}, box)
	pairPocket(t, rig.desk.home())
	p := readPhone(helloOver(t, rig.desk, 0, pocketHello))
	p.sees(t, "desk", sample.PhoneID(desk))
	p.sees(t, "build-box", sample.PhoneID(box))

	for _, tt := range []struct {
		name, host, id, text, confirm, refusal string
	}{
		{"wrong host", "desk", sample.PhoneID(box), "Check the test", "y", notOnList},
		{"missing consent", "", sample.PhoneID(desk), "Check the test", "", "needs confirm"},
		{"multiline", "", sample.PhoneID(desk), "Check\nConfirm", "y", "one line"},
		{"permission", "", sample.PhoneID(question), "Check the test", "y", "permission prompt"},
		{"local", "", sample.PhoneID(desk), "Check the test", "y", ""},
		{"relay", "build-box", sample.PhoneID(box), "Run the checks", "y", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := p.act(t, tt.name, proto.Act{
				RecID: proto.ChatSendAct, Host: tt.host, ID: tt.id, Text: tt.text, Confirm: tt.confirm,
			})
			if (tt.refusal == "" && got.Err != "") || !strings.Contains(got.Err, tt.refusal) {
				t.Fatalf("got %q, want %q", got.Err, tt.refusal)
			}
		})
	}
	if len(rig.deskRan.all()) != 2 || len(rig.boxRan.all()) != 2 {
		t.Fatal("only the two confirmed, listed messages should type and submit")
	}
	got := p.act(t, "handoff while waiting", proto.Act{
		RecID: proto.ChatHandoffAct, ID: sample.PhoneID(question), Confirm: "y",
		Text: `{"agent":"codex","account":"default"}`,
	})
	if !strings.Contains(got.Err, "Answer the session") {
		t.Fatalf("a pending permission was not guarded: %q", got.Err)
	}
}

func TestChatHandoffConfirmsTheHostAccountAndKeepsThePane(t *testing.T) {
	s, ran := switchTest(t)
	x, ok := s.sessionAt("%1")
	if !ok {
		t.Fatal("missing source session")
	}
	id := sample.PhoneID(x)
	relay := &client{relay: true}
	s.mu.Lock()
	s.cur.Ships = &ships.Report{Ships: []ships.Ship{
		{Number: 24, Title: "Retry timeouts", Note: "CI running", Session: ships.SessionRef{ID: x.SessionID, Pane: x.Pane}},
		{Number: 22, Title: "Older work", Session: ships.SessionRef{ID: "older", Pane: x.Pane}},
	}}
	s.mu.Unlock()
	act := proto.Act{ID: id, RecID: proto.ChatDestinationsAct, Person: true}
	options := s.chatAct(t.Context(), relay, "", act)
	var destinations proto.ChatDestinations
	if err := json.Unmarshal(options.Body, &destinations); err != nil || destinations.Pane != x.Pane {
		t.Fatalf("destinations: %q, %v", options.Err, err)
	}
	if len(destinations.PullRequests) != 1 || destinations.PullRequests[0].Number != 24 || destinations.PullRequests[0].Status != "CI running" {
		t.Fatalf("pull requests from this session = %+v", destinations.PullRequests)
	}
	var selected proto.ChatDestination
	for _, choice := range destinations.Choices {
		if choice.Agent == "codex" {
			selected = choice
		}
	}
	if selected.Account == "" {
		t.Fatal("no account was named for Codex")
	}
	act.RecID = proto.ChatHandoffAct
	act.Confirm = "y"
	act.Text = `{"agent":"codex","account":"changed"}`
	if got := s.chatAct(t.Context(), relay, "", act); !strings.Contains(got.Err, "switch again") || len(*ran) != 0 {
		t.Fatalf("account check: %q, %q", got.Err, *ran)
	}
	body, err := json.Marshal(selected)
	if err != nil {
		t.Fatal(err)
	}
	act.Text = string(body)
	got := s.chatAct(t.Context(), relay, "", act)
	if got.Err != "" || len(seatLaunches(*ran)) != 1 {
		t.Fatalf("handoff: %q, %q", got.Err, *ran)
	}
}
