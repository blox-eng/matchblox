package proto

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// A phone token is keyed by its host: the same folder on two hosts gives
// two tokens, and neither is a plain hash anyone can check a guess with.
func TestPhoneTokenIsKeyedPerHost(t *testing.T) {
	const dir = "/srv/work/repo"
	a, b := PhoneToken([]byte("host-a-secret-0123456789abcdef01"), dir), PhoneToken([]byte("host-b-secret-0123456789abcdef01"), dir)
	if a == b {
		t.Fatalf("two hosts gave one token %q", a)
	}
	if a != PhoneToken([]byte("host-a-secret-0123456789abcdef01"), dir) {
		t.Fatal("one host gave two tokens")
	}
	for _, plain := range []string{dir, "matchblox-phone-token\x00" + dir} {
		sum := sha256.Sum256([]byte(plain))
		if h := hex.EncodeToString(sum[:]); strings.HasPrefix(h, strings.TrimPrefix(a, "t:")) {
			t.Fatalf("the token %q is sha256 of %q", a, plain)
		}
	}
}
