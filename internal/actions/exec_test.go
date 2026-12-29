package actions

import (
	"strings"
	"testing"
)

// TestExecSaysWhatTheProgramSaid: gh says why GitHub refuses a merge on
// stderr. The error holds it, with no control character and no flood.
func TestExecSaysWhatTheProgramSaid(t *testing.T) {
	err := Exec(t.Context(), []string{"sh", "-c", `printf 'X \033[31mBase branch was modified\033[0m.\nTry again.\n' >&2; exit 1`})
	if err == nil || !strings.HasSuffix(err.Error(), "X Base branch was modified. Try again.") {
		t.Errorf("%v", err)
	}
	if err = Exec(t.Context(), []string{"sh", "-c", `head -c 100000 /dev/zero | tr '\0' a >&2; exit 1`}); err == nil || len(err.Error()) > 600 {
		t.Errorf("%d bytes", len(err.Error()))
	}
	if err = Exec(t.Context(), []string{"sh", "-c", "exit 3"}); err == nil || err.Error() != "exit status 3" {
		t.Errorf("with no words: %v", err)
	}
	if err = Exec(t.Context(), []string{"true"}); err != nil {
		t.Errorf("one that ran: %v", err)
	}
}
