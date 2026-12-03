package panestream

import (
	"strconv"
	"strings"
)

// Streams tells if tmux of version v (as tmux -V says it, without "tmux ")
// can stream a pane: control mode's pause-after and ignore-size came in 3.2.
func Streams(v string) bool {
	v = strings.TrimPrefix(v, "next-")
	if v == "master" {
		return true
	}
	major, minor, ok := strings.Cut(v, ".")
	if !ok {
		return false
	}
	maj, err := strconv.Atoi(major)
	if err != nil {
		return false
	}
	digits := strings.TrimRightFunc(minor, func(r rune) bool { return r < '0' || r > '9' })
	mnr, err := strconv.Atoi(digits)
	if err != nil {
		return false
	}
	return maj > 3 || maj == 3 && mnr >= 2
}
