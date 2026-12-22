package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

const (
	apiMenu = "────\n Bash command\n\n   go test ./...\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. Yes, and don't ask again for go test commands in /work/app\n   3. No, and tell Claude what to do differently (esc)\n\n Esc to cancel\n"
	webMenu = "────\n Bash command\n\n   rm -rf build\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No, and tell Claude what to do differently (esc)\n\n Esc to cancel\n"
)

// ticketDesk lists viewAPI and viewWeb, each waiting at its own menu, to
// Pocket and to a second paired phone, and records each key the panes get.
type ticketDesk struct {
	s       *Service
	pocket  *phoneReader
	mu      sync.Mutex
	screens map[string]string
	keys    [][]string
}

func newTicketDesk(t *testing.T) *ticketDesk {
	t.Helper()
	s, pocket := viewDesk(t, "")
	was := chooseSettle
	chooseSettle = 10 * time.Millisecond
	t.Cleanup(func() { chooseSettle = was })
	d := &ticketDesk{s: s, pocket: pocket, screens: map[string]string{viewAPI.Pane: apiMenu, viewWeb.Pane: webMenu}}
	s.ScreenOf = func(pane string) (string, bool, bool) {
		d.mu.Lock()
		defer d.mu.Unlock()
		text, ok := d.screens[pane]
		return text, false, ok
	}
	s.Actions.Run = func(argv []string) error {
		if slices.Contains(argv, "send-keys") {
			d.mu.Lock()
			d.keys = append(d.keys, argv)
			d.mu.Unlock()
		}
		return nil
	}
	d.publish(viewAPI, viewWeb)
	return d
}

// publish shows each session waiting at the menu its pane draws.
func (d *ticketDesk) publish(xs ...sample.Session) {
	d.mu.Lock()
	var out []sample.Session
	for _, x := range xs {
		x.Prompt = said.PromptOf(d.screens[x.Pane], x.Agent)
		out = append(out, x)
	}
	d.mu.Unlock()
	publishSessions(d.s, nil, append(out, viewCursor)...)
}

func (d *ticketDesk) pressed() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.keys)
}

// promptOf waits for p's newest snapshot to give the session named name a
// prompt with a ticket other than not.
func promptOf(t *testing.T, p *phoneReader, name, not string) said.Prompt {
	t.Helper()
	var got said.Prompt
	eventually(t, "a ticket for "+name, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		if n := len(p.snapshots); n > 0 {
			for _, x := range p.snapshots[n-1].Sessions {
				if x.Name == name && x.Prompt != nil && x.Prompt.Ticket != "" && x.Prompt.Ticket != not {
					got = *x.Prompt
					return true
				}
			}
		}
		return false
	})
	return got
}

func pickAct(pane string, p said.Prompt, n int) proto.Act {
	text := ""
	if n >= 1 && n <= len(p.Options) {
		text = p.Options[n-1].Text
	}
	return proto.Act{RecID: proto.ChoosePrefix + pane, Ticket: p.Ticket, Text: string(rune('0'+n)) + "\x00" + text + "\x00" + p.Sign}
}

const noAnswer = "not sent: only the console or your paired phone answers a menu"

func TestAMenuTicketWorksOnceForAnyOption(t *testing.T) {
	d := newTicketDesk(t)
	p := promptOf(t, d.pocket, "api", "")
	pick := pickAct(viewAPI.Pane, p, 2)
	pick.Confirm = "y" // "don't ask again" widens
	if got := d.pocket.act(t, "pick", pick); got.Err != "" {
		t.Fatalf("option 2: %q", got.Err)
	}
	if n := d.pressed(); n != 1 || !slices.Contains(d.keys[0], "2") {
		t.Fatalf("keys %q, want the digit 2 once", d.keys)
	}
	if got := d.pocket.act(t, "replay", pick); got.Err != noAnswer {
		t.Fatalf("a replayed ticket: %q", got.Err)
	}
	if n := d.pressed(); n != 1 {
		t.Fatalf("a replay pressed a key: %q", d.keys)
	}
}

func TestAMenuTicketOfAnotherPhoneIsRefused(t *testing.T) {
	d := newTicketDesk(t)
	keys := filepath.Join(d.s.Home, ".ssh", "authorized_keys")
	b, err := os.ReadFile(keys)
	if err != nil {
		t.Fatal(err)
	}
	second := strings.NewReplacer(pocketDevice, otherPhone, "Pocket0", "Other00", "phone:pocket", "phone:other").Replace(string(b))
	if err := os.WriteFile(keys+".new", []byte(string(b)+second), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(keys+".new", keys); err != nil { // no snapshot reads a half-written file
		t.Fatal(err)
	}
	d.s.broadcast()
	other := chatHello
	other.Device = otherPhone
	o := readPhone(helloOver(t, d.s, 0, other))
	theirs := promptOf(t, o, "api", "")
	mine := promptOf(t, d.pocket, "api", "")
	if theirs.Ticket == mine.Ticket {
		t.Fatal("two phones share a ticket")
	}
	if got := d.pocket.act(t, "theirs", pickAct(viewAPI.Pane, theirs, 1)); got.Err != noAnswer {
		t.Fatalf("another phone's ticket: %q", got.Err)
	}
	if n := d.pressed(); n != 0 {
		t.Fatalf("keys %q", d.keys)
	}
}

func TestAMenuTicketAnswersOnlyItsMenuAndAgent(t *testing.T) {
	d := newTicketDesk(t)
	p := promptOf(t, d.pocket, "api", "")
	if got := d.pocket.act(t, "web", pickAct(viewWeb.Pane, p, 1)); got.Err != noAnswer {
		t.Fatalf("api's ticket on web's menu: %q", got.Err)
	}
	p = promptOf(t, d.pocket, "api", p.Ticket)
	web := promptOf(t, d.pocket, "web", "")
	stale := pickAct(viewAPI.Pane, p, 1)
	stale.Text = "1\x00Yes\x00" + web.Sign
	if got := d.pocket.act(t, "sign", stale); got.Err != noAnswer {
		t.Fatalf("api's ticket with web's sign: %q", got.Err)
	}
	p = promptOf(t, d.pocket, "api", p.Ticket)
	withPID := pickAct(viewAPI.Pane, p, 1)
	withPID.PID, withPID.Start = viewAPI.PID+1, viewAPI.Start
	if got := d.pocket.act(t, "pid", withPID); got.Err != noAnswer {
		t.Fatalf("a pick that names another process: %q", got.Err)
	}
	p = promptOf(t, d.pocket, "api", p.Ticket)
	restarted := viewAPI
	restarted.PID = 99
	d.publish(restarted, viewWeb)
	if got := d.pocket.act(t, "restarted", pickAct(viewAPI.Pane, p, 1)); got.Err == "" {
		t.Fatal("a ticket for the agent before a restart answered the new one")
	}
	if n := d.pressed(); n != 0 {
		t.Fatalf("keys %q", d.keys)
	}
}

func TestAMenuTicketAfterTheMenuChangedIsRefused(t *testing.T) {
	d := newTicketDesk(t)
	p := promptOf(t, d.pocket, "api", "")
	d.mu.Lock()
	d.screens[viewAPI.Pane] = strings.Replace(apiMenu, "go test ./...", "rm -rf /work/app", 1)
	d.mu.Unlock()
	if got := d.pocket.act(t, "changed", pickAct(viewAPI.Pane, p, 1)); got.Err != proto.QuestionChanged {
		t.Fatalf("a pick after the menu changed: %q", got.Err)
	}
	if n := d.pressed(); n != 0 {
		t.Fatalf("keys %q", d.keys)
	}
}

func TestAMenuTicketPicksNoOptionTheMenuLacks(t *testing.T) {
	d := newTicketDesk(t)
	p := promptOf(t, d.pocket, "api", "")
	out := pickAct(viewAPI.Pane, p, 7)
	out.Text = "7\x00Yes, always\x00" + p.Sign
	if got := d.pocket.act(t, "seven", out); got.Err != proto.QuestionChanged {
		t.Fatalf("option 7 of 3: %q", got.Err)
	}
	p = promptOf(t, d.pocket, "api", p.Ticket)
	if got := d.pocket.act(t, "zero", pickAct(viewAPI.Pane, p, 0)); got.Err == "" {
		t.Fatal("option 0 was taken")
	}
	if n := d.pressed(); n != 0 {
		t.Fatalf("keys %q", d.keys)
	}
}

func TestAMenuTicketNeedsAPairedPhone(t *testing.T) {
	d := newTicketDesk(t)
	stranger := chatHello
	stranger.Device = otherPhone
	o := readPhone(helloOver(t, d.s, 0, stranger))
	eventually(t, "the stranger's list", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return len(o.snapshots) > 0 && len(o.snapshots[len(o.snapshots)-1].Sessions) == 3
	})
	o.mu.Lock()
	for _, x := range o.snapshots[len(o.snapshots)-1].Sessions {
		if x.Prompt != nil && x.Prompt.Ticket != "" {
			t.Errorf("an unpaired device got a ticket for %s", x.Name)
		}
	}
	o.mu.Unlock()
	p := promptOf(t, d.pocket, "api", "")
	if got := o.act(t, "stranger", pickAct(viewAPI.Pane, p, 1)); got.Err != noAnswer {
		t.Fatalf("an unpaired device with Pocket's ticket: %q", got.Err)
	}
	p = promptOf(t, d.pocket, "api", p.Ticket)
	if err := os.WriteFile(filepath.Join(d.s.Home, ".ssh", "authorized_keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := d.pocket.act(t, "revoked", pickAct(viewAPI.Pane, p, 1)); got.Err != noAnswer {
		t.Fatalf("a revoked phone's ticket: %q", got.Err)
	}
	if n := d.pressed(); n != 0 {
		t.Fatalf("keys %q", d.keys)
	}
}

// TestAWideningOptionNeedsThePhonesConfirm: an option that lets the agent
// run without asking presses nothing from a phone without its confirm, and
// keeps the ticket for the confirmed retry; any other option is one tap.
func TestAWideningOptionNeedsThePhonesConfirm(t *testing.T) {
	d := newTicketDesk(t)
	p := promptOf(t, d.pocket, "api", "")
	if got := d.pocket.act(t, "bare", pickAct(viewAPI.Pane, p, 2)); got.Err != widensUnconfirmed {
		t.Fatalf("a widening option with no confirm: %q", got.Err)
	}
	if n := d.pressed(); n != 0 {
		t.Fatalf("an unconfirmed widening option pressed %q", d.keys)
	}
	confirmed := pickAct(viewAPI.Pane, p, 2)
	confirmed.Confirm = "y"
	if got := d.pocket.act(t, "confirmed", confirmed); got.Err != "" {
		t.Fatalf("the confirmed retry on the same ticket: %q", got.Err)
	}
	if n := d.pressed(); n != 1 || !slices.Contains(d.keys[0], "2") {
		t.Fatalf("keys %q, want the digit 2 once", d.keys)
	}
	if got := d.pocket.act(t, "again", confirmed); got.Err != noAnswer {
		t.Fatalf("a confirmed ticket shown twice: %q", got.Err)
	}

	web := promptOf(t, d.pocket, "web", "")
	if got := d.pocket.act(t, "one tap", pickAct(viewWeb.Pane, web, 1)); got.Err != "" {
		t.Fatalf("a narrow option with no confirm: %q", got.Err)
	}
	if n := d.pressed(); n != 2 {
		t.Fatalf("keys %q, want a second press", d.keys)
	}
}
