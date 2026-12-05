package gitread

import (
	"bytes"
	"testing"
)

// PanicForTest adds a command, "panic", whose read panics.
func PanicForTest(t *testing.T) {
	commands["panic"] = func(*repo, *bytes.Buffer, []string) error { panic("a read went wrong") }
	t.Cleanup(func() { delete(commands, "panic") })
}
