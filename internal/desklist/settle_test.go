package desklist

import (
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

func at(d time.Duration) time.Time { return t0.Add(d) }

func rowOf(pid, group int) Row { return Row{Key: Key{"desk", pid}, Group: group} }

// order is the rows' keys and groups, as a screen draws them.
func order(rows []Row) [][2]int {
	out := make([][2]int, len(rows))
	for i, r := range rows {
		out[i] = [2]int{r.Key.PID, r.Group}
	}
	return out
}

func drawnAs(t *testing.T, got, want []Row) {
	t.Helper()
	if !slices.Equal(order(got), order(want)) {
		t.Fatalf("drawn %v, want %v", order(got), order(want))
	}
}

func TestAMoveIntoNeedsYouIsAtOnce(t *testing.T) {
	var st Settle
	st.Apply([]Row{rowOf(1, Working), rowOf(2, Working)}, at(0))
	fresh := []Row{rowOf(2, Waits), rowOf(1, Working)}
	got, wait := st.Apply(fresh, at(time.Second))
	drawnAs(t, got, fresh)
	if wait != 0 {
		t.Errorf("wait %v, want none", wait)
	}
}

func TestAMoveOutOfNeedsYouWaitsThreeSeconds(t *testing.T) {
	var st Settle
	shown := []Row{rowOf(1, Waits), rowOf(2, Working)}
	st.Apply(shown, at(0))
	fresh := []Row{rowOf(2, Working), rowOf(1, Working)}
	got, wait := st.Apply(fresh, at(0))
	drawnAs(t, got, shown)
	if wait != SettleFor {
		t.Errorf("wait %v, want %v", wait, SettleFor)
	}
	got, wait = st.Apply(fresh, at(time.Second))
	drawnAs(t, got, shown)
	if wait != 2*time.Second {
		t.Errorf("wait %v at 1s, want 2s", wait)
	}
	got, wait = st.Apply(fresh, at(3*time.Second))
	drawnAs(t, got, fresh)
	if wait != 0 {
		t.Errorf("wait %v at 3s, want none", wait)
	}
}

func TestAHeldBackRowKeepsItsFreshData(t *testing.T) {
	var st Settle
	st.Apply([]Row{rowOf(1, Waits), rowOf(2, Working)}, at(0))
	fresh := []Row{rowOf(2, Working), rowOf(1, Working)}
	fresh[1].Asks = false
	fresh[1].Session.Name = "renamed"
	got, _ := st.Apply(fresh, at(time.Second))
	if got[0].Key.PID != 1 || got[0].Session.Name != "renamed" || got[0].Group != Waits {
		t.Errorf("held-back row: %+v, want pid 1 with fresh data under its shown group", got[0])
	}
}

func TestEachChangeStartsTheWaitAgain(t *testing.T) {
	var st Settle
	shown := []Row{rowOf(1, Working), rowOf(2, Working), rowOf(3, Quiet)}
	st.Apply(shown, at(0))
	st.Apply([]Row{rowOf(1, Working), rowOf(2, Quiet), rowOf(3, Quiet)}, at(0))
	last := []Row{rowOf(2, Working), rowOf(1, Quiet), rowOf(3, Quiet)}
	st.Apply(last, at(2*time.Second))
	got, _ := st.Apply(last, at(4*time.Second))
	drawnAs(t, got, shown)
	got, wait := st.Apply(last, at(5*time.Second))
	drawnAs(t, got, last)
	if wait != 0 {
		t.Errorf("wait %v at 5s, want none", wait)
	}
}

func TestANewSessionShowsAtOnce(t *testing.T) {
	var st Settle
	st.Apply([]Row{rowOf(1, Working)}, at(0))
	fresh := []Row{rowOf(1, Working), rowOf(2, Quiet)}
	got, wait := st.Apply(fresh, at(time.Second))
	drawnAs(t, got, fresh)
	if wait != 0 {
		t.Errorf("wait %v, want none", wait)
	}
}

func TestAChainChangeIsAtOnce(t *testing.T) {
	var st Settle
	a, b := rowOf(1, Working), rowOf(2, Working)
	a.Chain, b.Chain = "c1", "c1"
	st.Apply([]Row{a, b}, at(0))
	b.Chain, b.Tag, b.Group = "", "c1", Held
	a.Chain, a.Tag, a.Group = "", "c1", Quiet
	fresh := []Row{a, b}
	got, _ := st.Apply(fresh, at(time.Second))
	drawnAs(t, got, fresh)
}

func TestAPlaceChangeIsAtOnce(t *testing.T) {
	var st Settle
	st.Apply([]Row{rowOf(1, Working), rowOf(2, Working)}, at(0))
	b := rowOf(2, Working)
	b.Session.Place = 1000
	fresh := []Row{b, rowOf(1, Working)}
	got, wait := st.Apply(fresh, at(time.Second))
	drawnAs(t, got, fresh)
	if wait != 0 {
		t.Errorf("wait %v, want none: the person's own drag shows at once", wait)
	}
}
