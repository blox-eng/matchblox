package desklist

import (
	"slices"
	"time"
)

// SettleFor is how long the order must stay still before rows move (the
// owner, 2026-12-12: a calm list; 3 s as orca settles its sidebar).
const SettleFor = 3 * time.Second

// Settle keeps the drawn order still while sessions work. The zero Settle
// is ready.
type Settle struct {
	shown   []Row
	last    []Row // the last fresh rows Apply had
	pending time.Time
}

// Apply is the order to draw for fresh at now, and how long until the
// order may change with no new fresh: 0 when it shows fresh.
//
// A new or a gone session, a row that moves into NEEDS YOU or into or out
// of SHIP, a change of chain and the person's own place show at once. Any other change of
// place waits until the order has been still for SettleFor; each new
// change starts the wait again.
// Meanwhile each row keeps its drawn place and group, with fresh data.
func (st *Settle) Apply(fresh []Row, now time.Time) ([]Row, time.Duration) {
	if st.atOnce(fresh) {
		return st.take(fresh), 0
	}
	if !sameOrder(fresh, st.last) {
		st.pending = now
	}
	st.last = fresh
	held := heldBack(st.shown, fresh)
	if sameOrder(held, fresh) {
		return st.take(fresh), 0
	}
	if left := st.pending.Add(SettleFor).Sub(now); left > 0 {
		return held, left
	}
	return st.take(fresh), 0
}

func (st *Settle) take(fresh []Row) []Row {
	st.shown, st.last, st.pending = fresh, fresh, time.Time{}
	return fresh
}

// atOnce: fresh changes something the person must see now.
func (st *Settle) atOnce(fresh []Row) bool {
	if st.shown == nil || len(fresh) != len(st.shown) {
		return true
	}
	was := make(map[Key]Row, len(st.shown))
	for _, r := range st.shown {
		was[r.Key] = r
	}
	for _, r := range fresh {
		w, ok := was[r.Key]
		if !ok || r.Group == Waits && w.Group != Waits || inShip(r) != inShip(w) || shipPlace(r) != shipPlace(w) ||
			r.Chain != w.Chain || r.Tag != w.Tag || r.Head != w.Head ||
			r.Session.Place != w.Session.Place {
			return true
		}
	}
	return false
}

// shipPlace is the person's own place of r in the merge queue.
func shipPlace(r Row) float64 {
	if r.Session.Ship == nil {
		return 0
	}
	return r.Session.Ship.Place
}

// heldBack is shown's order and groups with fresh's data.
func heldBack(shown, fresh []Row) []Row {
	now := make(map[Key]Row, len(fresh))
	for _, r := range fresh {
		now[r.Key] = r
	}
	out := make([]Row, len(shown))
	for i, r := range shown {
		f := now[r.Key]
		f.Group = r.Group
		out[i] = f
	}
	return out
}

func sameOrder(a, b []Row) bool {
	return slices.EqualFunc(a, b, func(x, y Row) bool { return x.Key == y.Key && x.Group == y.Group })
}
