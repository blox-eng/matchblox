package retry

import (
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

func TestTakeNeverMatchesAnotherCall(t *testing.T) {
	dir := t.TempDir()
	if err := Open(dir, "/tmp/tmux-1/default", "%5", "s1", "h1", t0); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ socket, pane, hash string }{
		"another hash":   {"/tmp/tmux-1/default", "%5", "h2"},
		"another pane":   {"/tmp/tmux-1/default", "%6", "h1"},
		"another socket": {"/tmp/tmux-1/spike", "%5", "h1"},
		"no hash":        {"/tmp/tmux-1/default", "%5", ""},
	} {
		if Take(dir, c.socket, c.pane, c.hash, t0) {
			t.Errorf("%s: taken", name)
		}
	}
	if !Has(dir, "/tmp/tmux-1/default", "%5", t0) {
		t.Fatal("a miss dropped the record")
	}
}

func TestTakeIsOnce(t *testing.T) {
	dir := t.TempDir()
	if err := Open(dir, "sock", "%5", "s1", "h1", t0); err != nil {
		t.Fatal(err)
	}
	if !Take(dir, "sock", "%5", "h1", t0.Add(time.Second)) {
		t.Fatal("the retried call is not taken")
	}
	if Take(dir, "sock", "%5", "h1", t0.Add(2*time.Second)) || Has(dir, "sock", "%5", t0) {
		t.Fatal("taken twice")
	}
}

func TestStaleOrBrokenRecordsAreGone(t *testing.T) {
	dir := t.TempDir()
	if err := Open(dir, "sock", "%5", "s1", "h1", t0); err != nil {
		t.Fatal(err)
	}
	if Take(dir, "sock", "%5", "h1", t0.Add(MaxOpen+time.Second)) {
		t.Error("a stale record is taken")
	}
	broken := t.TempDir()
	if err := os.WriteFile(path(broken, "sock", "%5"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if Take(broken, "sock", "%5", "h1", t0) || Take(t.TempDir(), "sock", "%5", "h1", t0) {
		t.Error("a broken or missing file is taken")
	}
}

func TestCloseDropsOnlyItsPane(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"%5", "%6"} {
		if err := Open(dir, "sock", p, "s1", "h1", t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := Close(dir, "sock", "%5"); err != nil {
		t.Fatal(err)
	}
	if Has(dir, "sock", "%5", t0) || !Has(dir, "sock", "%6", t0) {
		t.Fatal("Close dropped the wrong record")
	}
}

func TestTakeMissIsFast(t *testing.T) {
	dir := t.TempDir()
	for i := range 50 {
		if err := Open(dir, "sock", "%"+strconv.Itoa(i), "s1", "h1", t0); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	for range 1000 {
		Take(dir, "sock", "%99", "h1", t0)
	}
	if per := time.Since(start) / 1000; per > 5*time.Millisecond {
		t.Fatalf("a miss takes %v", per)
	}
}

// Two hooks once both took one record on macOS, where two unlinks of one
// path can both return nil: the claim must not rest on the remove alone.
func TestTwoHooksTakeOnce(t *testing.T) {
	for name, rm := range map[string]func(string) error{
		"this OS":                       os.Remove,
		"a remove that always succeeds": func(p string) error { _ = os.Remove(p); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			remove = rm
			t.Cleanup(func() { remove = os.Remove })
			twoHooksTakeOnce(t)
		})
	}
}

func twoHooksTakeOnce(t *testing.T) {
	dir := t.TempDir()
	for round := range 300 {
		if err := Open(dir, "sock", "%5", "s1", "h1", t0); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var won atomic.Int32
		for range 20 {
			wg.Go(func() {
				if Take(dir, "sock", "%5", "h1", t0) {
					won.Add(1)
				}
			})
		}
		wg.Wait()
		if won.Load() != 1 {
			t.Fatalf("round %d: %d hooks took the record, want 1", round, won.Load())
		}
	}
}
