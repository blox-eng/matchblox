package push

import (
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/review"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

// Account data leaves room for session status and the APNs start envelope.
const accountBytesBudget = 2700

// Build is the content state of one state.Doc: the counts, the session the
// island leads with, the usage of each account, and the stoker. It holds
// numbers, states, times, percents and phone ids only.
// chainState is a chain's word for its neediest session's: a wait asks, a
// finish waits for the owner to look.
var chainState = map[string]string{"review": "asks", "waits": "asks", "done": "waits", "out": "quiet", "burns": "burns", "idle": "quiet", "parked": "quiet"}

// chainOf is the chain a session is in; its first when it is in several.
func chainOf(v *state.ChainsView, sessionID string) (chains.Chain, bool) {
	if v == nil || sessionID == "" {
		return chains.Chain{}, false
	}
	for _, c := range v.Chains {
		for _, m := range c.Members {
			if m.SessionID == sessionID {
				return c, true
			}
		}
	}
	return chains.Chain{}, false
}

func Build(doc state.Doc, hostFP string, n *Numbers, now time.Time) ContentState {
	cs := ContentState{Host: Host8(hostFP), Accounts: []AccountUse{}}
	if doc.Stoker != nil {
		cs.Stoker = doc.Stoker.On
	}

	// What each session does, by id. A queue item is the truth for a wait or
	// a finish; a session in neither is out (a limit stops it), burns, or is idle.
	type cand struct {
		s     sample.Session
		state string
		since time.Time
	}
	// A held session shows only in HELD, whoever holds it: it counts in no
	// wait, needs nothing and never leads (owner, 2026-12-09).
	parked := map[string]bool{}
	for _, s := range doc.Sessions {
		if s.SessionID != "" && proto.Held(doc, s) {
			parked[s.SessionID] = true
		}
	}
	// A review that needs the owner leads, as on the desk.
	reviewed := func(s sample.Session) bool {
		return slices.ContainsFunc(doc.Reviews, func(r review.Summary) bool { return review.NeedsOwner(r.State) && r.Of(s.Pane, s.Name) })
	}
	items := map[string]queue.Item{}
	for _, it := range doc.Queue {
		if it.State != queue.StatePermission && it.State != queue.StateQuestion && it.State != queue.StateFinished || parked[it.SessionID] {
			continue
		}
		if old, ok := items[it.SessionID]; !ok || waits(it) && !waits(old) || waits(it) == waits(old) && it.Since.Before(old.Since) {
			items[it.SessionID] = it
		}
		if waits(it) {
			cs.Wait++
			if it.Since.After(cs.WaitAt) {
				cs.WaitAt = it.Since.UTC()
			}
		}
	}
	var cands []cand
	for _, s := range doc.Sessions {
		if proto.Held(doc, s) {
			continue
		}
		if s.SessionID == "" {
			if reviewed(s) {
				cs.Need++ // counted as on the desk; with no number it cannot lead
			}
			continue
		}
		c := cand{s: s}
		switch it, ok := items[s.SessionID]; {
		case ok && waits(it):
			c.state, c.since = "waits", it.Since
		case ok:
			c.state, c.since = "done", it.Since
		case !s.Out.IsZero():
			c.state = "out"
		case s.Busy:
			c.state = "burns"
		default:
			c.state = "idle" // alive: the match stays lit (owner, 2026-11-27)
		}
		if reviewed(s) {
			c.state, c.since = "review", time.Time{} // the need wins over the burn, as on the desk
		}
		if c.state == "burns" {
			cs.Burn++
		}
		cands = append(cands, c)
	}
	// A wait before a done before an out before a burn before an idle before a
	// parked one; of the waits and dones the one that changed last (owner,
	// 2026-11-27), of the others the one prompted last.
	rank := map[string]int{"review": -1, "waits": 0, "done": 1, "out": 2, "burns": 3, "idle": 4}
	slices.SortStableFunc(cands, func(a, b cand) int {
		if a.state != b.state {
			return rank[a.state] - rank[b.state]
		}
		if a.state == "waits" || a.state == "done" {
			return b.since.Compare(a.since)
		}
		return b.s.Started.Compare(a.s.Started)
	})
	needKind := map[string]string{queue.StatePermission: "command", queue.StateQuestion: "question", queue.StateFinished: "done"}
	for _, c := range cands {
		if c.state != "review" && c.state != "waits" && c.state != "done" {
			break // the sort puts them first
		}
		kind := needKind[items[c.s.SessionID].State]
		if c.state == "review" {
			kind = "review"
		}
		cs.Need++
		if len(cs.Needs) < MaxNeeds {
			cs.Needs = append(cs.Needs, Need{N: n.Session(c.s.SessionID), Kind: kind, ID: sample.PhoneID(c.s)})
		}
	}
	if len(cands) > 0 {
		c := cands[0]
		st := c.state
		switch st {
		case "review":
			st = "waits" // for the owner's review
		}
		top := &Top{N: n.Session(c.s.SessionID), State: st, Out: c.s.Out.UTC(), ID: sample.PhoneID(c.s)}
		if c.s.Progress != nil {
			top.Pct = step5(c.s.Progress.Pct)
		}
		cs.Top = top
	}
	// The neediest session's chain; none when it is in no chain, and the
	// island shows that session alone.
	if len(cands) > 0 {
		cs.Chain = topChain(doc, cands[0].s.SessionID, cands[0].state, n)
	}

	for _, a := range doc.Limits {
		works := slices.ContainsFunc(doc.Sessions, func(s sample.Session) bool {
			return s.Busy && s.Provider == a.Provider && s.Account == a.Account && s.AccountDir == a.Dir
		})
		au := AccountUse{N: n.Account(a.Provider, a.Account), Lasts: true, Idle: !works}
		for _, u := range a.Uses(now) {
			pct := min(100, max(0, int(math.Round(u.Pct))))
			au.Windows = append(au.Windows, WindowUse{Name: u.Name, Pct: pct, Resets: u.Resets.UTC(), Spent: pct >= 100 && works})
		}
		if len(au.Windows) == 0 {
			continue
		}
		if f := a.Forecast; f != nil && !f.Lasts {
			au.Lasts, au.RunsOut = false, f.Out.UTC()
		}
		cs.Accounts = append(cs.Accounts, au)
	}
	slices.SortFunc(cs.Accounts, func(a, b AccountUse) int { return a.N - b.N })
	cs.Accounts, cs.MoreAccounts = fitAccounts(cs.Accounts)
	return cs
}

// Keep all the usage percentages if possible. If the account list grows too
// large, leave out reset and forecast times before leaving out any accounts.
func fitAccounts(accounts []AccountUse) ([]AccountUse, int) {
	encoded, _ := json.Marshal(accounts)
	if len(encoded) <= accountBytesBudget {
		return accounts, 0
	}
	for i := range accounts {
		accounts[i].RunsOut = time.Time{}
		for j := range accounts[i].Windows {
			accounts[i].Windows[j].Resets = time.Time{}
		}
	}
	used := 2 // brackets
	for i, account := range accounts {
		encoded, _ := json.Marshal(account)
		used += len(encoded)
		if i > 0 {
			used++ // comma
		}
		if used > accountBytesBudget {
			return accounts[:i], len(accounts) - i
		}
	}
	return accounts, 0
}

// topChain is the island's chain of the session sessionID of doc, whose
// state is state; nil when it is in no chain.
func topChain(doc state.Doc, sessionID, state string, n *Numbers) *TopChain {
	ch, ok := chainOf(doc.Chains, sessionID)
	if !ok {
		return nil
	}
	tc := &TopChain{N: n.Chain(ch.ID), State: chainState[state]}
	for _, u := range doc.Stokers {
		if u.View.On {
			tc.Stokers++
		}
		if u.Chain == ch.ID {
			tc.Done, tc.Steps = u.View.PlanProgress()
		}
	}
	return tc
}

func waits(it queue.Item) bool {
	return it.State == queue.StatePermission || it.State == queue.StateQuestion
}

// step5 rounds a percent down to a multiple of 5, within 0..100.
func step5(p int) int { return min(100, max(0, p)) / 5 * 5 }
