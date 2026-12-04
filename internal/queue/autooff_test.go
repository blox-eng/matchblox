package queue

import (
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/sample"
)

const autoOffLine = "Auto mode did not come back after a retry."

// stateOf is the state of the one item of session s1 after a merge with
// sess, "" when it has none.
func stateOf(t *testing.T, q *Queue, sess sample.Session, now time.Time) string {
	t.Helper()
	q.Merge([]sample.Session{sess}, now)
	var got []Item
	for _, it := range q.Items() {
		if it.SessionID == "s1" {
			got = append(got, it)
		}
	}
	switch len(got) {
	case 0:
		return ""
	case 1:
		return got[0].State
	}
	t.Fatalf("two items for one session: %+v", got)
	return ""
}

func TestAutoOffComesAfterAPromptAndBeforeAFinish(t *testing.T) {
	q := New()
	idle := session("s1", "%1", "api", "idle", time.Minute)
	q.Apply(hooks.Event{Name: "Stop", SessionID: "s1", Pane: "%1", At: at(0)})
	q.SetAutoOff("s1", "%1", autoOffLine, at(1))
	if got := stateOf(t, q, idle, at(2)); got != StateAutoOff {
		t.Fatalf("after a finish: %q, want %q", got, StateAutoOff)
	}
	q.Apply(hooks.Event{Name: "Notification", Kind: hooks.KindPermission, SessionID: "s1", Pane: "%1", At: at(3)})
	if got := stateOf(t, q, idle, at(4)); got != StatePermission {
		t.Fatalf("at a prompt: %q, want %q", got, StatePermission)
	}
	q.Apply(hooks.Event{Name: "PostToolUse", SessionID: "s1", Pane: "%1", At: at(5)})
	if got := stateOf(t, q, idle, at(6)); got != StateAutoOff {
		t.Fatalf("after the prompt: %q, want %q", got, StateAutoOff)
	}
	q.ClearAutoOff("s1")
	if got := stateOf(t, q, idle, at(7)); got != "" {
		t.Fatalf("after the clear: %q, want no item (the prompt replaced the finish)", got)
	}
}

func TestAutoOffShowsWhileTheSessionWorks(t *testing.T) {
	q := New()
	q.Apply(hooks.Event{Name: "UserPromptSubmit", SessionID: "s1", Pane: "%1", At: at(0)})
	q.SetAutoOff("s1", "%1", autoOffLine, at(1))
	busy := session("s1", "%1", "api", "busy", 0)
	if got := stateOf(t, q, busy, at(30)); got != StateAutoOff {
		t.Fatalf("while busy: %q, want %q", got, StateAutoOff)
	}
	items := q.Items()
	if items[0].LastLine != autoOffLine || items[0].Name != "api" || items[0].Target != "lab:1.1" {
		t.Errorf("item %+v", items[0])
	}
}

func TestAutoOffOutlivesAPromptButNotTheSession(t *testing.T) {
	idle := session("s1", "%1", "api", "idle", time.Minute)
	q := New()
	q.SetAutoOff("s1", "%1", autoOffLine, at(0))
	q.Apply(hooks.Event{Name: "UserPromptSubmit", SessionID: "s1", Pane: "%1", At: at(1)})
	if got := stateOf(t, q, idle, at(2)); got != StateAutoOff {
		t.Fatalf("after a prompt is sent: %q, want %q", got, StateAutoOff)
	}
	q.Apply(hooks.Event{Name: "SessionEnd", SessionID: "s1", Pane: "%1", At: at(3)})
	if got := stateOf(t, q, idle, at(4)); got == StateAutoOff {
		t.Fatal("after SessionEnd: the auto-off item stays")
	}

	q = New()
	q.SetAutoOff("s1", "%1", autoOffLine, at(0))
	q.Forget([]string{"s1"}, at(1))
	if got := stateOf(t, q, idle, at(2)); got == StateAutoOff {
		t.Fatal("after Forget: the auto-off item stays")
	}

	q = New()
	q.Apply(hooks.Event{Name: "Stop", SessionID: "s1", Pane: "%1", At: at(0)})
	q.SetAutoOff("s1", "%1", autoOffLine, at(0))
	q.Merge(nil, at(1).Add(UnseenGrace+time.Second))
	if _, ok := q.autoOff["s1"]; ok {
		t.Fatal("a session the sampler lost keeps its auto-off entry past UnseenGrace")
	}
}

func TestAutoOffShowsForASessionWithNoHooks(t *testing.T) {
	q := New()
	q.SetAutoOff("s1", "%1", autoOffLine, at(0))
	if got := stateOf(t, q, session("s1", "%1", "api", "idle", time.Minute), at(1)); got != StateAutoOff {
		t.Fatalf("got %q, want %q", got, StateAutoOff)
	}
	menu := session("s1", "%1", "api", "idle", time.Minute)
	menu.Permits = true
	if got := stateOf(t, q, menu, at(2)); got != StatePermission {
		t.Fatalf("at a prompt read from the pane: %q, want %q", got, StatePermission)
	}
	q.Merge(nil, at(3).Add(UnseenGrace+time.Second))
	if _, ok := q.autoOff["s1"]; ok {
		t.Fatal("a session with no hooks that the sampler lost keeps its auto-off entry")
	}
}
