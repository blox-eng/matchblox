package sample_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/state"
)

func TestPhoneIDIsTwelveHexOfPanePIDStart(t *testing.T) {
	s := sample.Session{Pane: "%3", PID: 41, Start: 9}
	sum := sha256.Sum256([]byte("%3/41/9"))
	want := hex.EncodeToString(sum[:])[:12]
	if got := sample.PhoneID(s); got != want {
		t.Errorf("PhoneID = %q, want %q", got, want)
	}
	p := proto.Phone(state.Doc{Sessions: []sample.Session{s}}, "desk")
	if got := p.Sessions[0].ID; got != want {
		t.Errorf("Phone id = %q, want %q", got, want)
	}
}
