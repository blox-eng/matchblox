//go:build !linux && !(darwin && !ios)

package review

// Ancestry reads no process table here: a push owns no pane, and its
// review goes to a session started in its checkout.
func Ancestry() []int { return nil }

// PidNamespace is "": none is known here.
func PidNamespace() string { return "" }
