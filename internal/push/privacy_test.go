package push

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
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
// name keyed by the desk's secret, which no dictionary of names reverses
// without it. The same name keeps its tag.
func TestMachineTag(t *testing.T) {
	key, other := []byte("desk-secret"), []byte("another-desk")
	if got := MachineTag("alice@203.0.113.7", "f10f7812", key); got != "f10f7812" {
		t.Fatalf("tag %q, want the trusted Host8", got)
	}
	a := MachineTag("alice@203.0.113.7", "", key)
	if len(a) != 8 || strings.Trim(a, "0123456789abcdef") != "" {
		t.Fatalf("tag %q, want 8 lowercase hex", a)
	}
	if a != MachineTag("alice@203.0.113.7", "", key) {
		t.Fatal("the same name got two tags")
	}
	if a == MachineTag("alice@203.0.113.7", "", other) {
		t.Fatal("another desk's secret gives the same tag: it is not keyed")
	}
	if a == MachineTag("build-box", "", key) {
		t.Fatal("two names share a tag")
	}
}

// With no Host8, a machine's tag is keyed by a secret of the desk's own,
// kept in its state dir: the host key fingerprint is public, and the relay
// sees this machine's Host8. A restart keeps the secret, and so the tags.
func TestMachineTagKeyIsTheDesksSecret(t *testing.T) {
	dir := t.TempDir()
	c := &clock{t: t0}
	s := NewSender(&fakeRelay{}, phones(nil), openNumbers(t, t.TempDir()), dir, fp, c.now)
	tag := s.Tag("build-box")
	s.Close()
	m := hmac.New(sha256.New, []byte(fp))
	m.Write([]byte("build-box"))
	if tag == hex.EncodeToString(m.Sum(nil)[:4]) {
		t.Fatalf("tag %s is keyed by the public host key fingerprint", tag)
	}
	again := NewSender(&fakeRelay{}, phones(nil), openNumbers(t, t.TempDir()), dir, fp, c.now)
	defer again.Close()
	if got := again.Tag("build-box"); got != tag {
		t.Fatalf("tag %s after a restart, was %s", got, tag)
	}
	fi, err := os.Stat(filepath.Join(dir, "tag.key"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 || fi.Size() != 32 {
		t.Fatalf("tag.key: mode %v, %d bytes; want 0600 and 32", fi.Mode().Perm(), fi.Size())
	}
}

// A pane id names its tmux server, which the builder chose: a buzz's
// collapse id, which the relay and Apple read, carries the pane only as a
// hash.
func TestCollapseIDCarriesNoServerName(t *testing.T) {
	r := &fakeRelay{}
	p, _ := phone(t, "a", true, false)
	s := newSender(t, r, &clock{t: t0}, p)
	s.handle(waiting("3@alice-server"))
	ev := ofKind(r.take(), "device")
	if len(ev) != 1 {
		t.Fatalf("buzz events %+v", ev)
	}
	id := ev[0].CollapseID
	if !strings.HasPrefix(id, Host8(fp)) || len(id) > 64 {
		t.Fatalf("collapse id %q, want this machine's Host8 first, at most 64 bytes", id)
	}
	if strings.Contains(id, "@") || strings.Contains(id, "alice-server") {
		t.Fatalf("collapse id %q carries the pane's server", id)
	}
}
