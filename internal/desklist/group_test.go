package desklist

import (
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// groupCase is one session in the list: what mod changes of a session at
// rest, its queue row, and whether the person holds it.
type groupCase struct {
	mod  func(*sample.Session)
	wait *queue.Item
	held bool
	want string
}

func (c groupCase) group(t *testing.T) string {
	t.Helper()
	x := sample.Session{Name: "kindle-web", Pane: "%1", SessionID: "s1", PID: 5_000_001, Status: "idle", Idle: time.Minute}
	if c.mod != nil {
		c.mod(&x)
	}
	doc := state.Doc{}
	doc.Sessions = []sample.Session{x}
	if c.wait != nil {
		it := *c.wait
		it.Pane, it.SessionID, it.Since = "%1", "s1", t0
		doc.Queue = []queue.Item{it}
	}
	if c.held {
		doc.Holds = []proto.Hold{{SessionID: "s1", Pane: "%1"}}
	}
	rows, _ := Build(Input{Hosts: []HostState{{Name: "desk", State: proto.State{Doc: doc}}}})
	if len(rows) != 1 {
		t.Fatalf("%d rows", len(rows))
	}
	return GroupNames[rows[0].Group]
}

var (
	reminder = &queue.Item{State: queue.StateQuestion, Reminder: true}
	finished = &queue.Item{State: queue.StateFinished}
	question = &queue.Item{State: queue.StateQuestion}
	permit   = &queue.Item{State: queue.StatePermission}
)

func busy(x *sample.Session)     { x.Busy, x.Status = true, "busy" }
func cold(x *sample.Session)     { x.Idle = 26 * time.Hour }
func stopped(x *sample.Session)  { x.Out = t0.Add(time.Hour) }
func atMenu(x *sample.Session)   { x.Permits = true }
func reports(x *sample.Session)  { x.Reported, x.Status = true, sample.StatusWaiting }
func shell(x *sample.Session)    { x.Shells = []sample.Shell{{}} }
func inShell(x *sample.Session)  { x.Status = sample.StatusShell }
func inAgents(x *sample.Session) { x.Status = sample.StatusAgents }

// TestGroupOfToday: the group of a session that no merge queue speaks for.
func TestGroupOfToday(t *testing.T) {
	for name, c := range map[string]groupCase{
		"at rest":                   {want: "QUIET"},
		"its turn ended":            {wait: finished, want: "NEEDS YOU"},
		"a reminder of its turn":    {wait: reminder, want: "NEEDS YOU"},
		"a question":                {wait: question, want: "NEEDS YOU"},
		"a permission":              {wait: permit, want: "NEEDS YOU"},
		"a drawn menu":              {mod: atMenu, want: "NEEDS YOU"},
		"its own report of a wait":  {mod: reports, want: "NEEDS YOU"},
		"it works":                  {mod: busy, wait: question, want: "WORKING"},
		"its subagents work":        {mod: inAgents, want: "WORKING"},
		"in a shell":                {mod: inShell, want: "WORKING"},
		"a shell of it runs":        {mod: shell, want: "WORKING"},
		"a question over a shell":   {mod: shell, wait: question, want: "NEEDS YOU"},
		"cold":                      {mod: cold, want: "QUIET"},
		"a question of another day": {mod: cold, wait: question, want: "QUIET"},
		"its limit stopped it":      {mod: stopped, wait: finished, want: "QUIET"},
		"held":                      {held: true, want: "HELD"},
		"held, and it asks":         {mod: atMenu, held: true, want: "HELD"},
	} {
		if got := c.group(t); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
