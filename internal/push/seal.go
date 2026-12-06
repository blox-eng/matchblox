package push

import (
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/json"
	"fmt"

	"github.com/blox-eng/matchblox/internal/queue"
	"github.com/blox-eng/matchblox/internal/state"
)

// buzzInfo is the HPKE info string; the phone opens with the same one.
const buzzInfo = "matchblox buzz v1"

// lineMax is how many characters of an item's last line a buzz carries.
const lineMax = 120

// Seal seals plain to the phone's X25519 key (32 raw bytes) with HPKE base
// mode: DHKEM(X25519, HKDF-SHA256), HKDF-SHA256, ChaCha20Poly1305, info
// "matchblox buzz v1", empty AAD. The result is enc (32 bytes) followed by the
// ciphertext; CryptoKit's Curve25519_SHA256_ChachaPoly suite opens it.
func Seal(notifyKey, plain []byte) ([]byte, error) {
	pub, err := ecdh.X25519().NewPublicKey(notifyKey)
	if err != nil {
		return nil, fmt.Errorf("notify key: %w", err)
	}
	pk, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return nil, err
	}
	return hpke.Seal(pk, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), []byte(buzzInfo), plain)
}

// BuzzLine is the text of a buzz: `work-1 · api waits: "Run the migration?"`,
// with the session's chain before its name when it is in one:
// `work-1 · hearth · api asks: …`.
// The word is asks for a permission, finished its turn for a finish, else
// waits. The last line is cut to 120 characters and left out when the item
// has none.
func BuzzLine(hostLabel string, item queue.Item, cv *state.ChainsView) string {
	word := "waits"
	switch item.State {
	case queue.StatePermission:
		word = "asks"
	case queue.StateFinished:
		word = "finished its turn"
	}
	who := item.Name
	if c, ok := chainOf(cv, item.SessionID); ok {
		who = chainName(c) + " · " + who
	}
	line := fmt.Sprintf("%s · %s %s", hostLabel, who, word)
	if item.LastLine == "" {
		return line
	}
	r := []rune(item.LastLine)
	if len(r) > lineMax {
		r = r[:lineMax]
	}
	return line + ": \"" + string(r) + "\""
}

// sealedLine is the plaintext of a buzz: the line alone, which every app
// shows, or {"line":…,"machine":…,"answer":{…}} with the machine of a wait
// the desk relays, or an answer for an app that registered Answers.
func sealedLine(line, machine string, answer *Answer) []byte {
	if machine == "" && answer == nil {
		return []byte(line)
	}
	b, _ := json.Marshal(struct {
		Line    string  `json:"line"`
		Machine string  `json:"machine,omitempty"`
		Answer  *Answer `json:"answer,omitempty"`
	}{line, machine, answer}) // strings and numbers only: it cannot fail
	return b
}
