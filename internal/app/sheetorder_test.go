package app

import (
	"strings"
	"testing"
)

// TestALongOrderIsKeptWhole: an order of 600 characters was cut at 500 with
// no word. It lost its end, and the run that followed merged nothing.
func TestALongOrderIsKeptWhole(t *testing.T) {
	s := &sheet{}
	order := strings.Repeat("merge it in order. ", 40) // 760 characters
	for _, r := range order {
		s.typeText(string(r))
	}
	if s.text != order {
		t.Fatalf("the order kept %d of %d characters", len([]rune(s.text)), len([]rune(order)))
	}
	if room := orderRoom(s.text); room != "" {
		t.Fatalf("an order with room says %q", room)
	}
}

// TestAFullOrderSaysSo: the sheet says how much room is left near the
// limit, and at the limit it says the order is full.
func TestAFullOrderSaysSo(t *testing.T) {
	s := &sheet{text: strings.Repeat("a", maxOrder-40)}
	if room := orderRoom(s.text); room != "40 characters left" {
		t.Fatalf("near the limit: %q", room)
	}
	s.typeText(strings.Repeat("b", 60)) // a paste longer than the room
	if n := len([]rune(s.text)); n != maxOrder {
		t.Fatalf("a paste past the limit left %d characters, want %d", n, maxOrder)
	}
	if room := orderRoom(s.text); !strings.Contains(room, "full") {
		t.Fatalf("at the limit: %q", room)
	}
}
