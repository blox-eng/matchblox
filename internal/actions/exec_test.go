package actions

import (
	"fmt"
	"strings"
	"testing"
	"time"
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

// TestExecDoesNotWaitForAHelperThatStays: a program can leave one behind
// that holds its stderr. The step ends with the program, as it did.
func TestExecDoesNotWaitForAHelperThatStays(t *testing.T) {
	for script, want := range map[string]string{"sleep 30 & exit 0": "", "sleep 30 & echo no >&2; exit 1": "exit status 1: no"} {
		began := time.Now()
		err := Exec(t.Context(), []string{"sh", "-c", script})
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s: it took %v", script, took)
		}
		if got := fmt.Sprint(err); err == nil && want != "" || err != nil && got != want {
			t.Errorf("%s: %v, want %q", script, err, want)
		}
	}
}
