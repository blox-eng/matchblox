package push

import (
	"slices"
	"time"

	"github.com/blox-eng/matchblox/internal/desklist"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// Island is the island's content state over the desk's list. The usage,
// the stoker and the reviews are this machine's, as Build has them. The
// top, the counts and the lock screen's rows come from the desk's list of
// doc, this machine's, and machines, every other machine it reaches now:
// the same rows in the same order as the phone's home and the console.
// A machine the desk cannot reach is not in machines, so its rows never
// lead and never count.
//
// The top is the first row that waits for the person, on any machine; with
// none, the first that works; then the first that waits to merge, quiet or
// held. A row
// counts by its own need, not its chain's, and leads only with a session
// id, which its number needs.
//
// Dots are every row's state in the list's order, one letter each, for the
// island's dots; Back is when the first session a limit stopped comes back.
// A row of another machine names it by tag(name), never by name.
func Island(doc state.Doc, machines []desklist.HostState, tag func(name string) string, hostFP string, n *Numbers, now time.Time) ContentState {
	cs := Build(doc, hostFP, n, now)
	// The desk is named "": no machine it reaches is, so no name is shared.
	in := desklist.Input{Hosts: append([]desklist.HostState{{State: proto.State{Doc: doc}}}, machines...)}
	docs := map[string]state.Doc{"": doc}
	for _, m := range machines {
		docs[m.Name] = m.State.Doc
	}
	rows, ix := desklist.Build(in)

	// A review that needs the owner leads, as on the phone's home: Build
	// lists them first, and counts each reviewed session once.
	reviewed := Reviewed(doc)
	cs.Needs = slices.DeleteFunc(cs.Needs, func(nd Need) bool { return nd.Kind != "review" })
	cs.Need = 0
	for _, s := range doc.Sessions {
		if s.Name != "" && reviewed[s.Name] && !proto.Held(doc, s) {
			cs.Need++
		}
	}
	if len(cs.Needs) == 0 {
		cs.Top, cs.Chain = nil, nil
	}
	cs.Burn, cs.Wait, cs.WaitAt = 0, 0, time.Time{}
	tagOf := func(host string) string {
		if host == "" {
			return ""
		}
		return tag(host)
	}

	var lead *desklist.Row
	leadState, leadRank := "", len(desklist.GroupNames)
	var dots []byte
	for i, r := range rows {
		s, d := r.Session, docs[r.Host]
		if proto.Held(d, s) {
			continue // a held session shows only in HELD (owner, 2026-12-09)
		}
		if r.Host == "" && s.Name != "" && reviewed[s.Name] {
			dots = append(dots, dotOf["waits"])
			continue // counted as a review
		}
		st, own, it, queued := rowState(r, d, ix)
		switch own {
		case desklist.Waits:
			if st == "waits" {
				cs.Wait++
				if queued && it.Since.After(cs.WaitAt) {
					cs.WaitAt = it.Since.UTC()
				}
			}
			cs.Need++
			if s.SessionID != "" && len(cs.Needs) < MaxNeeds {
				cs.Needs = append(cs.Needs, Need{N: n.Session(s.SessionID), Kind: kindOf(s, it, queued), ID: sample.PhoneID(s), Host: tagOf(r.Host)})
			}
		case desklist.Working:
			cs.Burn++
		}
		dots = append(dots, dotOf[st])
		if st == "out" && (cs.Back.IsZero() || s.Out.Before(cs.Back)) {
			cs.Back = s.Out.UTC()
		}
		rank := own
		if own == desklist.Ship {
			rank = desklist.Quiet // it asks nothing and does not work
		}
		if s.SessionID != "" && rank < leadRank {
			lead, leadState, leadRank = &rows[i], st, rank
		}
	}
	cs.Dots, cs.More = capDots(dots)
	if cs.Top != nil || lead == nil {
		return cs // a review leads, or no row can
	}
	s := lead.Session
	top := &Top{N: n.Session(s.SessionID), State: leadState, Out: s.Out.UTC(), ID: sample.PhoneID(s), Host: tagOf(lead.Host), Asks: lead.Asks}
	if top.State == "parked" {
		top.State = "idle" // alive, and nothing for you to do
	}
	if s.Progress != nil {
		top.Pct = step5(s.Progress.Pct)
	}
	cs.Top = top
	if lead.Host == "" {
		// A chain's number is this machine's: another machine's chain
		// would take the name of one here with its id.
		cs.Chain = topChain(doc, s.SessionID, leadState, n)
	}
	return cs
}

// dotOf is a row's dot by its state: waits, burns (works), idle, done, or
// out (a limit stopped it). A held row is idle: alive, and nothing to do.
var dotOf = map[string]byte{"waits": 'w', "burns": 'b', "idle": 'i', "parked": 'i', "done": 'd', "out": 'o'}

// capDots keeps MaxDots of dots and says how many it left out.
func capDots(dots []byte) (string, int) {
	kept := capDotsTo(dots, MaxDots)
	return kept, len(dots) - len(kept)
}

// dotRank orders who gets a slot past the cap (#621): a wait, then work,
// then done or stopped by a limit, then idle.
var dotRank = map[byte]int{'w': 0, 'b': 1, 'd': 2, 'o': 2, 'i': 3}

// capDotsTo keeps at most max dots, the slots going by dotRank and the
// kept dots staying in the desk's order.
func capDotsTo(dots []byte, max int) string {
	if len(dots) <= max {
		return string(dots)
	}
	keep := make([]bool, len(dots))
	n := 0
	for rank := 0; rank <= 3 && n < max; rank++ {
		for i, d := range dots {
			r, ok := dotRank[d]
			if !ok {
				r = 3
			}
			if n < max && r == rank {
				keep[i] = true
				n++
			}
		}
	}
	out := make([]byte, 0, max)
	for i, d := range dots {
		if keep[i] {
			out = append(out, d)
		}
	}
	return string(out)
}

// Reviewed are the sessions of doc whose change waits for the owner's
// review: each counts as a wait, on the island and on the phone's rows.
func Reviewed(doc state.Doc) map[string]bool {
	reviewed := map[string]bool{}
	for _, r := range doc.Reviews {
		if review.NeedsOwner(r.State) {
			reviewed[r.Session] = true
		}
	}
	return reviewed
}

// Dot is row r's island dot. d is the state of r's machine, ix the list's
// index, and reviewed says r's change waits for the owner's review.
func Dot(r desklist.Row, d state.Doc, ix desklist.Index, reviewed bool) string {
	if reviewed {
		return string(dotOf["waits"])
	}
	st, _, _, _ := rowState(r, d, ix)
	return string(dotOf[st])
}

// rowState is row r's island state (waits, done, burns, idle, out or
// parked), its own group, and its queue row if it has one.
func rowState(r desklist.Row, d state.Doc, ix desklist.Index) (st string, own int, it queue.Item, queued bool) {
	s := r.Session
	it, queued = waitOf(d.Queue, s)
	_, held := desklist.HoldOf(d.Holds, s)
	_, head := ix.HeadRow(s)
	own = desklist.GroupOf(s, held, head, it, queued)
	switch own {
	case desklist.Waits:
		st = "done"
		if r.Asks || queued && waits(it) {
			st = "waits"
		}
	case desklist.Ship:
		st = "done"
	case desklist.Working:
		st = "burns"
	case desklist.Quiet:
		st = "idle"
		if !s.Out.IsZero() {
			st = "out"
		}
	default:
		st = "parked"
	}
	return st, own, it, queued
}

// waitOf is the queue row of s in q, the queue of s's own machine.
func waitOf(q []queue.Item, s sample.Session) (queue.Item, bool) {
	for _, it := range q {
		it.Host = s.Host
		if it, ok := desklist.WaitOf([]queue.Item{it}, s); ok {
			return it, true
		}
	}
	return queue.Item{}, false
}

// kindOf is what a session that waits wants, for the lock screen: a
// command, a question, or a look at its finished turn.
func kindOf(s sample.Session, it queue.Item, queued bool) string {
	switch {
	case s.Permits, queued && it.State == queue.StatePermission:
		return "command"
	case s.Asks, s.Ask != nil, queued && it.State == queue.StateQuestion:
		return "question"
	}
	return "done"
}
