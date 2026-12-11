package desklist

import (
	"slices"
	"strings"
	"testing"
)

// rowsOf turns "Q:a Q:b W:c" into rows: group letter, then name; a name
// "x/c1" is in chain c1.
func rowsOf(spec string) []Row {
	groups := map[string]int{"N": Waits, "W": Working, "Q": Quiet, "H": Held}
	var out []Row
	for _, f := range strings.Fields(spec) {
		g, name, _ := strings.Cut(f, ":")
		name, chain, _ := strings.Cut(name, "/")
		r := Row{Key: Key{PID: pidOf(name)}, Group: groups[g], Chain: chain}
		r.Session.Name = name
		out = append(out, r)
	}
	return out
}

func pidOf(name string) int {
	n := 0
	for _, c := range name {
		n = n*31 + int(c)
	}
	return n
}

func specOf(rows []Row) string {
	letter := map[int]string{Waits: "N", Working: "W", Quiet: "Q", Held: "H"}
	var out []string
	for _, r := range rows {
		s := letter[r.Group] + ":" + r.Session.Name
		if r.Chain != "" {
			s += "/" + r.Chain
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestHoldKeepsTheDrawnOrderInAGroup(t *testing.T) {
	got := specOf(Hold(rowsOf("Q:a Q:b Q:c"), rowsOf("Q:c Q:a Q:b")))
	if want := "Q:a Q:b Q:c"; got != want {
		t.Fatalf("held %q, want %q", got, want)
	}
}

func TestHoldLetsAGroupChangeThrough(t *testing.T) {
	got := specOf(Hold(rowsOf("N:x Q:a Q:b Q:c"), rowsOf("N:b N:x Q:c Q:a")))
	if want := "N:b N:x Q:a Q:c"; got != want {
		t.Fatalf("held %q, want %q", got, want)
	}
}

func TestHoldPlacesANewRowWhereFreshPutsIt(t *testing.T) {
	got := specOf(Hold(rowsOf("Q:a Q:b"), rowsOf("Q:b Q:new Q:a")))
	if want := "Q:a Q:new Q:b"; got != want {
		t.Fatalf("held %q, want %q", got, want)
	}
}

func TestHoldDropsAGoneRow(t *testing.T) {
	got := specOf(Hold(rowsOf("Q:a Q:gone Q:b"), rowsOf("Q:b Q:a")))
	if want := "Q:a Q:b"; got != want {
		t.Fatalf("held %q, want %q", got, want)
	}
}

func TestHoldKeepsAChainTogether(t *testing.T) {
	got := specOf(Hold(rowsOf("W:a W:h/c1 W:m/c1 W:b"), rowsOf("W:h/c1 W:m/c1 W:n/c1 W:b W:a")))
	if want := "W:a W:h/c1 W:m/c1 W:n/c1 W:b"; got != want {
		t.Fatalf("held %q, want %q", got, want)
	}
}

func TestHoldOfNothingIsFresh(t *testing.T) {
	fresh := rowsOf("Q:b Q:a")
	if got := Hold(nil, fresh); !slices.EqualFunc(got, fresh, func(a, b Row) bool { return a.Key == b.Key }) {
		t.Fatalf("held %s with nothing drawn", specOf(got))
	}
}
