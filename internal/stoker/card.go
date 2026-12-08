package stoker

import (
	"slices"
	"strings"
	"time"

	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/sample"
)

// Seat is a session the score counts.
type Seat struct {
	Session string `json:"session"`
	Name    string `json:"name,omitempty"`
}

// Card is the score of a run that ended: what the stoker watched and did,
// and how many of the sessions at work when it began are ready to go on.
type Card struct {
	Night     bool      `json:"night,omitempty"`
	Since     time.Time `json:"since"`
	Ended     time.Time `json:"ended"`
	Watched   int       `json:"watched"`
	Full      int       `json:"full"`
	Compacted int       `json:"compacted"`
	Waited    int       `json:"waited"`
	Given     int       `json:"given"` // context tokens the compacts gave back
	Ready     int       `json:"ready"`
	Of        int       `json:"of"`
	NotReady  []Miss    `json:"not_ready,omitempty"`
	// Left are the sessions ready to go on that the stoker chose not to
	// compact, with why: "69% · finishes ~79% · left alone".
	Left   []Miss  `json:"left_alone,omitempty"`
	Lapses []Lapse `json:"lapses,omitempty"`
	// Chains are the cards of the chain stokers the night ran, on the
	// host stoker's morning card, in family order.
	Chains []ChainCard `json:"chains,omitempty"`
}

// ChainCard is the card of a chain stoker's night: the chain's name and
// the stoker's id.
type ChainCard struct {
	Name   string `json:"name"`
	Stoker string `json:"stoker"`
	Card   Card   `json:"card"`
}

// Lapse is a stretch of the run the plan's limit stopped sessions: from
// the first sample that saw it to the reset.
type Lapse struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

// Miss is a session of the start that is not ready, and why. Out is the
// reset of a session the plan's limit stops; the console writes Why's
// "out until" with it in its own zone.
type Miss struct {
	Name string    `json:"name"`
	Why  string    `json:"why"`
	Out  time.Time `json:"out,omitzero"`
}

// atWork is a session the score follows: an agent with a session, not cold.
func atWork(s sample.Session) bool {
	return s.SessionID != "" && s.Age() != "cold" && s.Age() != "stale"
}

// Begin seats the sessions at work when the run starts.
func (m Mode) Begin(ss []sample.Session) Mode {
	m.Start, m.Watched = nil, nil
	for _, s := range ss {
		if atWork(s) {
			m.Start = append(m.Start, Seat{s.SessionID, s.Name})
			m.Watched = append(m.Watched, s.SessionID)
		}
	}
	return m
}

// Observe adds what a sample shows to the run; changed tells if the mode
// needs writing. waiting holds the panes the queue lists as waiting.
func (m Mode) Observe(ss []sample.Session, waiting map[string]bool, full sample.Full, now time.Time) (Mode, bool) {
	if !m.On || !m.Until.IsZero() && now.After(m.Until) {
		return m, false // a sample after the night's end (a host that slept) is not the night's
	}
	if m.Start == nil && m.Watched == nil {
		// A run an older build started: the first sample seats it.
		if m = m.Begin(ss); m.Start != nil {
			m, _ = m.observe(ss, waiting, full, now)
			return m, true
		}
	}
	return m.observe(ss, waiting, full, now)
}

func (m Mode) observe(ss []sample.Session, waiting map[string]bool, full sample.Full, now time.Time) (Mode, bool) {
	changed := false
	add := func(ids []string, id string) []string {
		if slices.Contains(ids, id) {
			return ids
		}
		changed = true
		return append(slices.Clip(ids), id)
	}
	for _, s := range ss {
		if !atWork(s) {
			continue
		}
		m.Watched = add(m.Watched, s.SessionID)
		if m.pace(s) {
			changed = true
		}
		if full.Reached(s) {
			m.Full = add(m.Full, s.SessionID)
		}
		if waits(s, waiting) {
			m.Waited = add(m.Waited, s.SessionID)
		}
		if !s.Out.IsZero() && !s.Busy && !slices.ContainsFunc(m.Lapses, func(l Lapse) bool { return l.Until.Sub(s.Out).Abs() < time.Minute }) {
			m.Lapses = append(slices.Clip(m.Lapses), Lapse{From: now, Until: s.Out})
			changed = true
		}
	}
	return m, changed
}

func waits(s sample.Session, waiting map[string]bool) bool {
	return waiting[s.Pane] || s.Permits || !s.ReportsWork() && s.Asks // a live report beats an old guess; a drawn menu is live too
}

// Score freezes the card of a run that ended, from the sessions as they
// are at its end and the run's steps.
func (m Mode) Score(ss []sample.Session, waiting map[string]bool, full sample.Full, run []Entry) Mode {
	m, _ = m.observe(ss, waiting, full, m.Ended) // the end counts, even between two samples
	c := Card{
		Night: m.Nightly, Since: m.Since, Ended: m.Ended,
		Watched: len(m.Watched), Full: len(m.Full), Waited: len(m.Waited), Of: len(m.Start),
		Lapses: m.Lapses,
	}
	for _, e := range run {
		if e.Result != Sent || e.Back.IsZero() {
			continue
		}
		c.Compacted++
		if e.After > 0 {
			c.Given += max(e.Before-e.After, 0)
		}
	}
	now := map[string]sample.Session{}
	for _, s := range ss {
		if s.SessionID != "" {
			now[s.SessionID] = s
		}
	}
	for _, seat := range m.Start {
		s, alive := now[seat.Session]
		var why []string
		var out time.Time
		switch {
		case !alive:
			why = append(why, "gone")
		case waits(s, waiting):
			why = append(why, "needs you")
		case !s.Out.IsZero() && !s.Busy:
			out = s.Out
			until := "out until " + limits.Until(s.Out, m.Ended)
			if s.OutWindow != "" {
				until = strings.Replace(s.OutWindow, "wk", "week", 1) + " limit · " + until
			}
			why = append(why, until)
		}
		var v Verdict
		if alive {
			var mark *Mark
			if mk, ok := m.Pace[seat.Session]; ok {
				mark = &mk
			}
			v = Decide(s, mark, full)
		}
		// After its reset a session past the line still needs its compact.
		if v.Compact {
			why = append(why, "needs a compact · "+v.Why+" · "+sample.Kilo(s.Tokens))
		}
		if len(why) == 0 {
			c.Ready++
			if v.Why != "" {
				c.Left = append(c.Left, Miss{Name: seat.Name, Why: pct(s.Tokens, s.Window) + " · " + v.Why + " · left alone"})
			}
			continue
		}
		c.NotReady = append(c.NotReady, Miss{Name: seat.Name, Why: strings.Join(why, " · "), Out: out})
	}
	m.Card = &c
	return m
}
