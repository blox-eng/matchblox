package app

import (
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
)

// waitKindSays is what the row of s says while the queue holds one item of
// state for it, or none when state is "".
func waitKindSays(t *testing.T, s sample.Session, state string) string {
	t.Helper()
	st := boardState(s)
	if state != "" {
		st.Queue = []queue.Item{waitFor(s, state, time.Minute)}
	}
	m := boardModel(t, st)
	_, says := m.cardSaid(m.all.sessions[0])
	return says
}

// TestAToolNameFromTheScreenNeverDrivesTheTerminal: the tool name is read
// off the agent's screen. One that carries an escape sequence shows no
// tool at all, and nothing of the sequence reaches the row.
func TestAToolNameFromTheScreenNeverDrivesTheTerminal(t *testing.T) {
	s := boardMatch("flint", time.Hour)
	s.Permits, s.Wait, s.WaitTool = true, "approval", "Bash\x1b]52;c;ZXZpbA==\x07"
	says := waitKindSays(t, s, queue.StatePermission)
	if strings.ContainsAny(says, "\x1b\x07") || strings.Contains(says, "ZXZpbA") {
		t.Fatalf("says %q carries the escape sequence", says)
	}
	if !strings.HasPrefix(says, "waits: approval") || strings.HasPrefix(says, "waits: approval · Bash") {
		t.Fatalf("says %q, want waits: approval with no tool", says)
	}
}

// TestTheRowSaysTheWaitKind: a waiting row says the kind of answer it
// needs, an approval (with its tool when the menu names it), a plan or a
// question, and then what it asks.
func TestTheRowSaysTheWaitKind(t *testing.T) {
	ship := &said.Ask{ID: "toolu_1", Questions: []said.Question{{Question: "Ship the tokens?"}}}
	for _, c := range []struct {
		name, state string
		set         func(*sample.Session)
		want        string
		exact       bool
	}{
		{name: "approval with its tool", state: queue.StatePermission, want: "waits: approval · Bash",
			set: func(s *sample.Session) { s.Permits, s.Wait, s.WaitTool = true, "approval", "Bash" }},
		{name: "approval with no tool", state: queue.StatePermission, want: "waits: approval",
			set: func(s *sample.Session) { s.Permits, s.Wait = true, "approval" }},
		{name: "a permission WaitOf cannot read", state: queue.StatePermission, want: "waits: approval",
			set: func(s *sample.Session) {}},
		{name: "a drawn permission menu with no queue item", want: "waits: approval",
			set: func(s *sample.Session) { s.Permits = true }},
		{name: "plan", state: queue.StatePermission, want: "waits: plan",
			set: func(s *sample.Session) { s.Wait = "plan" }},
		{name: "a question", state: queue.StateQuestion, want: "waits: question",
			set: func(s *sample.Session) {}},
		{name: "the ask tool, with its question after", state: queue.StateQuestion, want: "waits: question · Ship the tokens?", exact: true,
			set: func(s *sample.Session) { s.Asks, s.Ask = true, ship }},
		{name: "no wait", set: func(s *sample.Session) {}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := boardMatch("flint", time.Hour)
			c.set(&s)
			says := waitKindSays(t, s, c.state)
			switch {
			case c.want == "":
				if strings.HasPrefix(says, "waits:") {
					t.Fatalf("says %q, want no wait kind", says)
				}
			case c.exact && says != c.want, !c.exact && says != c.want && !strings.HasPrefix(says, c.want+" · "):
				t.Fatalf("says %q, want %q", says, c.want)
			}
		})
	}
}

// TestAnApprovalShowsItsCommandAsItIs: the marks of a command to approve are
// the command's own, whoever says that it is an approval.
func TestAnApprovalShowsItsCommandAsItIs(t *testing.T) {
	s := boardMatch("flint", time.Hour)
	s.Wait, s.LastLine = "approval", "echo `whoami`"
	if says := waitKindSays(t, s, ""); !strings.Contains(says, "echo `whoami`") {
		t.Errorf("says %q", says)
	}
}
