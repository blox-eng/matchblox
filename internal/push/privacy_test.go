package push

import (
	"crypto/ecdh"
	"encoding/json"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/desklist"
)

// TestIslandAndBuzzCarryNoHostName: a hosts-file entry may be user@address.
// Neither the island's content state nor a relayed buzz carries it in
// clear to the relay and Apple; the machine goes by its tag, and the buzz
// names it only inside the seal.
func TestIslandAndBuzzCarryNoHostName(t *testing.T) {
	const name = "alice@203.0.113.7"
	in := twoHosts(t)
	desk, box := in.Hosts[0].State, in.Hosts[1]
	box.Name = name

	var ev []Event
	var key *ecdh.PrivateKey
	// An older remote has no Host8 the desk trusts; a newer one has.
	for _, trusted := range []string{"", Host8(boxFP)} {
		r := &fakeRelay{}
		p, _ := phone(t, "a", true, true)
		q, k := answering(t, "b")
		s := newSender(t, r, &clock{t: t0}, p, q)
		s.Machines = func() []desklist.HostState { return []desklist.HostState{box} }
		s.handle(answered(desk).Doc)
		s.handleHost(name, trusted, approval("approval", false, t0))
		got := r.take()
		if len(ofKind(got, "start")) == 0 || len(ofKind(got, "device")) != 2 {
			t.Fatalf("want an island start and a buzz to each phone, got %+v", got)
		}
		ev, key = append(ev, got...), k
	}
	for _, e := range ev {
		wire, _ := json.Marshal(e) // what the relay is posted
		if strings.Contains(string(wire), name) || strings.Contains(string(e.Payload), name) {
			t.Fatalf("%s event carries %q in clear: %s", e.Kind, name, e.Payload)
		}
	}

	// The island names the machine by its tag, the buzz's seal by its name.
	cs := Island(answered(desk).Doc, []desklist.HostState{box}, func(string) string { return "0badc0de" }, fp, openNumbers(t, t.TempDir()), t0)
	if cs.Top == nil || cs.Top.Host != "0badc0de" || len(cs.Needs) == 0 || cs.Needs[0].Host != "0badc0de" {
		t.Fatalf("island %+v, want build-box's rows by its tag", cs)
	}
	var buzzes []Event
	for _, e := range ofKind(ev, "device") {
		if e.Target == "dev-b" {
			buzzes = append(buzzes, e)
		}
	}
	if plain := sealedOf(t, buzzes[len(buzzes)-1:], key); !strings.Contains(string(plain), `"machine":"`+name+`"`) {
		t.Fatalf("sealed %s, want the machine named inside", plain)
	}
}

// A machine's tag is its trusted Host8; with none, 8 hex characters of its
// name keyed by this machine's own keys, which no dictionary of names
// reverses without them. The same name keeps its tag.
func TestMachineTag(t *testing.T) {
	if got := MachineTag("alice@203.0.113.7", "f10f7812", fp); got != "f10f7812" {
		t.Fatalf("tag %q, want the trusted Host8", got)
	}
	a := MachineTag("alice@203.0.113.7", "", fp)
	if len(a) != 8 || strings.Trim(a, "0123456789abcdef") != "" {
		t.Fatalf("tag %q, want 8 lowercase hex", a)
	}
	if a != MachineTag("alice@203.0.113.7", "", fp) {
		t.Fatal("the same name got two tags")
	}
	if a == MachineTag("alice@203.0.113.7", "", boxFP) {
		t.Fatal("another machine's keys give the same tag: it is not keyed")
	}
	if a == MachineTag("build-box", "", fp) {
		t.Fatal("two names share a tag")
	}
}
