package service

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/push"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/setup"
	"github.com/blox-eng/matchblox/internal/transport"
)

// TestRelayedWaitPushesOnceWithCollapseID: a permission on build-box buzzes
// the desk's phone once, named build-box, tagged with build-box's own
// Host8 and pane, as build-box's own buzz would be.
func TestRelayedWaitPushesOnceWithCollapseID(t *testing.T) {
	key := filepath.Join(t.TempDir(), "ssh_host_ed25519_key.pub")
	if err := os.WriteFile(key, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl root@box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fp, err := setup.HostKeyFingerprint(key)
	if err != nil {
		t.Fatal(err)
	}
	box8 := push.Host8(fp)

	// app asks a permission on build-box.
	x := sample.Session{Agent: "claude", Pane: "%3", PID: 9, Start: 3, Name: "app", SessionID: "s-app", Cwd: "/w/app", Status: "idle", Permits: true}
	box := newTest(t, time.Hour)
	box.Host = "build-box"
	box.HostKeyFiles = func() []string { return []string{key} }
	box.sample = func() sample.Snapshot { return sample.Snapshot{At: time.Now(), Sessions: []sample.Session{x}} }
	boxCtx := run(t, box)

	r := &pushRelay{}
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ph := push.Registration{Device: "0123456789ab", RegisterRequest: push.RegisterRequest{
		DeviceToken: "tok-a", NotifyKey: k.PublicKey().Bytes(), Buzz: true,
		Grants: map[string]string{"device:tok-a": "g-dev"},
	}}
	desk, _ := pushService(t, r, ph)
	desk.Now = nil
	desk.Host = "desk"
	desk.KnownKeys = func(_ context.Context, host string) []string {
		if host == "build-box" {
			return []string{fp}
		}
		return nil
	}
	desk.HostsPath = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(desk.HostsPath, []byte("build-box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk.DialHost = func(context.Context, string) (transport.Conn, error) {
		a, b := net.Pipe()
		go box.Handle(boxCtx, transport.NewConn(b)) //nolint:errcheck // ends with the test
		return transport.NewConn(a), nil
	}
	run(t, desk)

	ev := r.waitFor(t, 1)
	sum := sha256.Sum256([]byte("%3"))
	if want := box8 + hex.EncodeToString(sum[:8]); ev[0].Kind != "device" || ev[0].CollapseID != want {
		t.Fatalf("the relayed buzz %+v, want collapse id %q", ev[0], want)
	}
	var body struct {
		Buzz push.Buzz `json:"buzz"`
	}
	if err := json.Unmarshal(ev[0].Payload, &body); err != nil {
		t.Fatal(err)
	}
	if body.Buzz.Host != box8 || body.Buzz.Via == "" || body.Buzz.ID != sample.PhoneID(x) {
		t.Fatalf("buzz %+v", body.Buzz)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(r.all()); n != 1 {
		t.Fatalf("the relay saw %d events, want one buzz: %+v", n, r.all())
	}
}
