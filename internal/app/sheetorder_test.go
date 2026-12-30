package app

import (
	"fmt"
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

// TestALongOrderShowsItsEnd: an order of 2,000 characters made a box of 42
// rows on a screen of 30. Its end, the gos and the send line were not on
// the screen.
func TestALongOrderShowsItsEnd(t *testing.T) {
	rows := make([]string, 42)
	for i := range rows {
		rows[i] = fmt.Sprint("row ", i)
	}
	above, shown := orderTail(rows)
	if above != 42-orderRows || len(shown) != orderRows || shown[len(shown)-1] != "row 41" {
		t.Fatalf("a long order shows %d rows after %d, ending %q", len(shown), above, shown[len(shown)-1])
	}
	if above, shown := orderTail([]string{"one", "two"}); above != 0 || len(shown) != 2 {
		t.Fatalf("a short order shows %d rows after %d", len(shown), above)
	}
	if above, shown := orderTail(nil); above != 0 || len(shown) != 1 {
		t.Fatalf("an empty order shows %d rows after %d", len(shown), above)
	}
}
