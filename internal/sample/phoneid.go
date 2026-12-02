package sample

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// PhoneID is a hash, so the phone never learns the process id.
func PhoneID(s Session) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s/%d/%d", s.Pane, s.PID, s.Start))
	return hex.EncodeToString(sum[:6])
}
