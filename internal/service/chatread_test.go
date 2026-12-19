package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/segments"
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

var (
	viewAPI    = claudeIn("%1", "a", "api", 11)
	viewWeb    = claudeIn("%2", "b", "web", 12)
	viewCursor = sample.Session{PID: 13, Start: 3, Pane: "%3", Name: "cli", Agent: "cursor-agent", Status: "idle"}
)

// viewDesk lists viewAPI, viewWeb and viewCursor, with seats kept in dir,
// to a paired phone that reads chat.
func viewDesk(t *testing.T, dir string) (*Service, *phoneReader) {
	t.Helper()
	s := seatsTest(t, dir)
	s.Home = t.TempDir()
	pairPocket(t, s.Home)
	publishSessions(s, nil, viewAPI, viewWeb, viewCursor)
	p := readPhone(helloOver(t, s, 0, chatHello))
	eventually(t, "the phone lists the sessions", func() bool { return len(p.views()) == 3 })
	return s, p
}

// views is each session's view by name in the newest snapshot.
func (p *phoneReader) views() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]string{}
	if n := len(p.snapshots); n > 0 {
		for _, x := range p.snapshots[n-1].Sessions {
			out[x.Name] = x.View
		}
	}
	return out
}

// docViews is each session's view by name as the service's doc gives it.
func docViews(s *Service) map[string]string {
	out := map[string]string{}
	for _, x := range proto.Phone(s.State().Doc, "").Sessions {
		out[x.Name] = x.View
	}
	return out
}

func viewAct(x sample.Session, view string) proto.Act {
	return proto.Act{RecID: proto.ChatViewAct, ID: sample.PhoneID(x), Text: view}
}

func TestAViewFromAnUnpairedPhoneChangesNothing(t *testing.T) {
	s, p := viewDesk(t, "")

	stranger := chatHello
	stranger.Device = "ba9876543210"
	other := readPhone(helloOver(t, s, 0, stranger))
	if got := other.act(t, "v1", viewAct(viewAPI, "terminal")); got.Err != notPaired {
		t.Fatalf("an unpaired device: %q, want %q", got.Err, notPaired)
	}
	never := sample.Session{Pane: "%9", PID: 77, Start: 1, Agent: "claude"}
	if got := p.act(t, "v2", viewAct(never, "terminal")); got.Err != notOnList {
		t.Fatalf("a session never shown: %q, want %q", got.Err, notOnList)
	}
	if err := os.WriteFile(filepath.Join(s.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := p.act(t, "v3", viewAct(viewAPI, "terminal")); got.Err != notPaired {
		t.Fatalf("a revoked phone: %q, want %q", got.Err, notPaired)
	}
	if st, _ := s.Segments.Seat(viewAPI.Pane, viewAPI.PID); st.View != "" {
		t.Fatalf("the seat keeps %q", st.View)
	}
	if got := docViews(s)["api"]; got != "chat" {
		t.Fatalf("api's view = %q, want chat", got)
	}
}

func TestABadViewIsRefused(t *testing.T) {
	s, p := viewDesk(t, "")
	for i, view := range []string{"<script>", "", "Chat", "terminal "} {
		got := p.act(t, fmt.Sprintf("bad%d", i), viewAct(viewAPI, view))
		if !strings.Contains(got.Err, "chat or terminal") {
			t.Fatalf("view %q: %q, want a refusal", view, got.Err)
		}
	}
	if st, _ := s.Segments.Seat(viewAPI.Pane, viewAPI.PID); st.View != "" {
		t.Fatalf("the seat keeps %q", st.View)
	}
}

func TestTheDefaultView(t *testing.T) {
	_, p := viewDesk(t, "")
	codex := codexIn1
	codex.Pane, codex.Name = "%5", "codex"
	views := p.views()
	if views["api"] != "chat" || views["web"] != "chat" {
		t.Fatalf("views = %v, want chat for the Claude sessions", views)
	}
	s := seatsTest(t, "")
	publishSessions(s, nil, codex)
	if got := docViews(s)["codex"]; got != "chat" {
		t.Fatalf("codex's view = %q, want chat", got)
	}
}

func TestOnlyClaudeAndCodexOfferChat(t *testing.T) {
	s, p := viewDesk(t, "")
	if got := p.views()["cli"]; got != "" {
		t.Fatalf("cursor-agent's view = %q, want none", got)
	}
	if got := p.act(t, "v1", viewAct(viewCursor, "chat")); !strings.Contains(got.Err, "no chat") {
		t.Fatalf("a view for cursor-agent: %q, want a refusal", got.Err)
	}
	if st, _ := s.Segments.Seat(viewCursor.Pane, viewCursor.PID); st.View != "" {
		t.Fatalf("the seat keeps %q", st.View)
	}
}

func TestTheViewChoiceIsKeptPerSession(t *testing.T) {
	dir := t.TempDir()
	_, p := viewDesk(t, dir)
	if got := p.act(t, "v1", viewAct(viewAPI, "terminal")); got.Err != "" {
		t.Fatal(got.Err)
	}
	eventually(t, "api shows the terminal", func() bool {
		v := p.views()
		return v["api"] == "terminal" && v["web"] == "chat"
	})

	again := seatsTest(t, dir)
	publishSessions(again, nil, viewAPI, viewWeb)
	if got := docViews(again); got["api"] != "terminal" || got["web"] != "chat" {
		t.Fatalf("views after a restart = %v", got)
	}
	if !again.Segments.Switch(viewAPI.Pane, viewAPI.PID, segments.Segment{Agent: "codex"}, time.Now()) {
		t.Fatal("no seat to switch")
	}
	codex := codexIn1
	codex.Name = "api"
	publishSessions(again, nil, codex, viewWeb)
	if got := docViews(again); got["api"] != "terminal" || got["web"] != "chat" {
		t.Fatalf("views after a switch to codex = %v", got)
	}
}

// TestTheViewChoiceReachesAFarMachine: the desk relays the choice, and the
// far machine keeps it on its own seat.
func TestTheViewChoiceReachesAFarMachine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	box := viewWeb
	rig := newPhoneRig(t, nil, box)
	far, err := segments.Open("")
	if err != nil {
		t.Fatal(err)
	}
	far.Observe(segments.Obs{Pane: box.Pane, Agent: box.Agent, SessionID: box.SessionID, PID: box.PID}, time.Now())
	rig.box.mu.Lock()
	rig.box.Segments = far
	rig.box.mu.Unlock()
	pairPocket(t, rig.desk.home())
	p := readPhone(helloOver(t, rig.desk, 0, chatHello))
	p.sees(t, "build-box", sample.PhoneID(box))

	a := viewAct(box, "terminal")
	a.Host = "build-box"
	if got := p.act(t, "v1", a); got.Err != "" {
		t.Fatal(got.Err)
	}
	if st, _ := far.Seat(box.Pane, box.PID); st.View != "terminal" {
		t.Fatalf("the far seat keeps %q, want terminal", st.View)
	}
	eventually(t, "the desk shows the far terminal", func() bool { return p.views()["web"] == "terminal" })
}
