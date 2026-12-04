package review

import (
	"os"
	"runtime"
	"testing"
)

// A push names its pusher by the hook's process line: this process, its
// parent, and so on up, never by an environment the agent can set.
func TestAncestryIsThisProcessAndItsParents(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no process table is read here")
	}
	got := Ancestry()
	if len(got) < 2 || got[0] != os.Getpid() || got[1] != os.Getppid() {
		t.Fatalf("Ancestry() = %v, want %d, then %d, then on up", got, os.Getpid(), os.Getppid())
	}
	if last := got[len(got)-1]; last <= 1 {
		t.Fatalf("Ancestry() = %v names init or no process", got)
	}
}
