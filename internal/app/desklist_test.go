package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/blox-eng/matchblox/internal/proto"
)

var deskListDir = filepath.Join("..", "..", "testdata", "desklist")

// TestConsoleOrderIsTheDeskListGolden: the console lists the two-host
// fixture in the order the shared list rules are held to. With -update it
// writes that order from the console.
func TestConsoleOrderIsTheDeskListGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(deskListDir, "two-hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		Hosts []struct {
			Name  string      `json:"name"`
			State proto.State `json:"state"`
		} `json:"hosts"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	home, peer := newFake(), newFake()
	m := New(Options{NoMotion: true, Conn: home, Peers: []Peer{{Host: in.Hosts[1].Name, Conn: peer}}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 132, Height: 30})
	next, _ = next.Update(stateMsg(in.Hosts[0].State))
	next, _ = next.Update(peerMsg{host: in.Hosts[1].Name, conn: peer, msg: stateMsg(in.Hosts[1].State)})
	m = next.(Model)
	type row struct {
		Host  string `json:"host"`
		Name  string `json:"name"`
		Group string `json:"group"`
	}
	var got []byte
	for _, s := range m.snap.Sessions {
		line, _ := json.Marshal(row{s.Host, s.Name, m.groupLabel(s)})
		got = append(append(got, line...), '\n')
	}
	golden := filepath.Join(deskListDir, "two-hosts.golden")
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("the console lists\n%s\nwant\n%s", got, want)
	}
}
