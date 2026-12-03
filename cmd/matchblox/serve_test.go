package main

import (
	"encoding/json"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/transport"
)

// relayDevice is the paired id of the key line the relay runs for.
const relayDevice = "a1b2c3d4e5f6"

// relayPair runs phoneRelay for the key line's device between a fake phone
// and a fake service, each over its own net.Pipe, and returns the far ends
// and the relay's result.
func relayPair(t *testing.T, device string) (phone, service transport.Conn, done <-chan error) {
	t.Helper()
	phoneNear, phoneFar := net.Pipe()
	serviceNear, serviceFar := net.Pipe()
	ch := make(chan error, 1)
	go func() { ch <- phoneRelay(transport.NewConn(phoneNear), transport.NewConn(serviceNear), device) }()
	phone, service = transport.NewConn(phoneFar), transport.NewConn(serviceFar)
	t.Cleanup(func() { phone.Close(); service.Close() })
	return phone, service, ch
}

func waitRelay(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("the relay did not end")
		return nil
	}
}

// A phone that opens with anything but a hello reaches nothing: a hook or a
// news ask would be a client the service trusts as local, and an act would
// run before the hello marks it a phone.
func TestPhoneRelayRefusesAHookFirst(t *testing.T) {
	for _, kind := range []proto.Kind{proto.KindHook, proto.KindNews, proto.KindAct} {
		t.Run(string(kind), func(t *testing.T) {
			phone, service, done := relayPair(t, "")
			got := make(chan proto.Envelope, 1)
			go func() {
				if env, err := service.Recv(); err == nil {
					got <- env
				}
				close(got)
			}()
			if err := phone.Send(kind, "", map[string]string{"pane": "%3"}); err != nil {
				t.Fatal(err)
			}
			if err := waitRelay(t, done); err == nil {
				t.Fatalf("the relay passed a first %s", kind)
			}
			if env, ok := <-got; ok {
				t.Fatalf("the service received %s", env.Kind)
			}
		})
	}
}

// Whatever the phone says it is, the service hears a phone, with the id
// of its key line; the rest of the
// stream passes both ways as it was sent.
func TestPhoneRelayRewritesAConsoleHello(t *testing.T) {
	phone, service, done := relayPair(t, relayDevice)
	// The service says hello first, and Pocket waits for it (its phone
	// mark) before it says its own: the relay must not hold it back.
	go func() { _ = service.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Phone: true}) }()
	if env, err := phone.Recv(); err != nil || env.Kind != proto.KindHello {
		t.Fatalf("phone got %v, %v before its hello", env.Kind, err)
	}
	sent := proto.Hello{Version: proto.Version, Binary: "0.60.0", Host: "ws-1", OS: "ios", Arch: "arm64", Client: proto.ClientConsole, Device: "ffffffffffff"}
	go func() { _ = phone.Send(proto.KindHello, "", sent) }()
	env, err := service.Recv()
	if err != nil || env.Kind != proto.KindHello {
		t.Fatalf("service got %v, %v", env.Kind, err)
	}
	var h proto.Hello
	if err := json.Unmarshal(env.Body, &h); err != nil {
		t.Fatal(err)
	}
	want := sent
	want.Client, want.Device = proto.ClientPhone, relayDevice // the key line's id, never the phone's word
	if !reflect.DeepEqual(h, want) {
		t.Fatalf("hello at the service = %+v, want %+v", h, want)
	}

	act := json.RawMessage(`{"action":"pick:%3","confirm":"y"}`)
	go func() { _ = phone.Send(proto.KindAct, "a1", act) }()
	env, err = service.Recv()
	if err != nil || env.Kind != proto.KindAct || env.ID != "a1" || string(env.Body) != string(act) {
		t.Fatalf("act at the service = %+v, %v", env, err)
	}

	snap := json.RawMessage(`{"sessions":[]}`)
	go func() { _ = service.Send(proto.KindSnapshot, "", snap) }()
	env, err = phone.Recv()
	if err != nil || env.Kind != proto.KindSnapshot || string(env.Body) != string(snap) {
		t.Fatalf("snapshot at the phone = %+v, %v", env, err)
	}

	phone.Close()
	if err := waitRelay(t, done); err != nil {
		t.Fatalf("the relay ended with %v after the phone left", err)
	}
}

// The device the service hears is the key line's: a phone that claims
// another in its hello cannot open or resume that device's streams.
func TestPhoneRelaySetsTheDeviceOfTheKeyLine(t *testing.T) {
	phone, service, _ := relayPair(t, "0123456789ab")
	go func() { _ = service.Send(proto.KindHello, "", proto.Hello{Version: proto.Version, Phone: true}) }()
	if _, err := phone.Recv(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = phone.Send(proto.KindHello, "", json.RawMessage(`{"version":1,"client":"phone","device":"ffffffffffff"}`))
	}()
	env, err := service.Recv()
	if err != nil || env.Kind != proto.KindHello {
		t.Fatalf("service got %v, %v", env.Kind, err)
	}
	var h proto.Hello
	if err := json.Unmarshal(env.Body, &h); err != nil {
		t.Fatal(err)
	}
	if h.Device != "0123456789ab" {
		t.Fatalf("device at the service = %q, want the key line's 0123456789ab", h.Device)
	}
}
