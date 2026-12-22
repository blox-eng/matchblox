package chat

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFollowBatchesNewEntries(t *testing.T) {
	path := writeLines(t, userLines(0, 3)...)
	w, err := Tail(path, 7, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	batches := make(chan []Entry, 100)
	done := make(chan error, 1)
	go func() {
		done <- Follow(ctx, path, 7, w.Mark, NewClaude(nil), 100*time.Millisecond, func(b []Entry) { batches <- b }, nil)
	}()

	for i := 3; i < 8; i++ {
		appendTo(t, path, userLine(i)+"\n")
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case b := <-batches:
		if len(b) != 5 || b[0].ID != "u3#0" || b[4].ID != "u7#0" {
			t.Fatalf("the batch holds %v, want u3 to u7", ids(b))
		}
		if b[0].Segment != 7 || b[0].At != "7:"+strconv.Itoa(len(userLine(0))*3+3) {
			t.Fatalf("the first entry is at %q in segment %d", b[0].At, b[0].Segment)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("no batch within 500 ms")
	}

	stop := time.Now().Add(time.Second)
	next := 8
	for time.Now().Before(stop) {
		appendTo(t, path, userLine(next)+"\n")
		next++
		time.Sleep(5 * time.Millisecond)
	}
	var got []Entry
	count := 0
	for len(got) < next-8 {
		select {
		case b := <-batches:
			got = append(got, b...)
			count++
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("got %d of %d entries", len(got), next-8)
		}
	}
	if count > 10 {
		t.Errorf("%d batches in a second, want at most 10", count)
	}
	for i, e := range got {
		if e.ID != "u"+strconv.Itoa(8+i)+"#0" {
			t.Fatalf("entry %d is %s: the follow lost or reordered one", i, e.ID)
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Follow did not end with its context")
	}
}

func ids(es []Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.ID
	}
	return out
}

// A line written over several polls waits for its newline, and one over
// RecordCap comes as a cut entry with its size.
func TestFollowWaitsForALineAndCutsABigOne(t *testing.T) {
	path := writeLines(t, userLine(0))
	w, err := Tail(path, 0, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	batches := make(chan []Entry, 100)
	go func() {
		_ = Follow(ctx, path, 0, w.Mark, NewClaude(nil), 10*time.Millisecond, func(b []Entry) { batches <- b }, nil)
	}()

	head, tail := `{"type":"user","uuid":"big","message":{"role":"user","content":"`, `"}}`
	body := strings.Repeat("a", 3<<20-len(head)-len(tail))
	appendTo(t, path, head+body[:1<<20])
	time.Sleep(50 * time.Millisecond)
	appendTo(t, path, body[1<<20:]+tail+"\n"+userLine(1)+"\n")
	var got []Entry
	for len(got) < 2 {
		select {
		case b := <-batches:
			got = append(got, b...)
		case <-time.After(time.Second):
			t.Fatalf("got %v, want the cut line and u1", ids(got))
		}
	}
	if got[0].Kind != KindCut || got[0].Extra["cut"] != "3145728" || len(got[0].Text) != TextCap || got[1].ID != "u1#0" {
		t.Fatalf("got %v (%s, cut %q, %d bytes), want a cut of 3145728 bytes, then u1", ids(got), got[0].Kind, got[0].Extra["cut"], len(got[0].Text))
	}
}

// Follow asks moved about once a second. When it says yes, Follow hands
// out what it read, and ends with ErrMoved.
func TestFollowEndsWhenMoved(t *testing.T) {
	path := writeLines(t, userLine(0))
	w, err := Tail(path, 0, 40, NewClaude(nil))
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	var gone atomic.Bool
	moved := func() bool { asked.Add(1); return gone.Load() }
	batches := make(chan []Entry, 100)
	done := make(chan error, 1)
	go func() {
		done <- Follow(t.Context(), path, 0, w.Mark, NewClaude(nil), 10*time.Millisecond, func(b []Entry) { batches <- b }, moved)
	}()
	// Asked about once a second: never on every 10 ms poll, which would be
	// about 110 asks here. A loaded machine polls slower, so fewer is fine.
	time.Sleep(time.Second + 100*time.Millisecond)
	if n := asked.Load(); n > 2 {
		t.Fatalf("moved was asked %d times in a second, want about once", n)
	}
	for deadline := time.Now().Add(10 * time.Second); asked.Load() < 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("moved was never asked")
		}
	}
	for len(batches) > 0 {
		<-batches
	}
	appendTo(t, path, userLine(1)+"\n")
	gone.Store(true)
	select {
	case err := <-done:
		if !errors.Is(err, ErrMoved) {
			t.Fatalf("Follow ended with %v, want ErrMoved", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Follow did not end when moved")
	}
	var got []Entry
	for len(batches) > 0 {
		got = append(got, <-batches...)
	}
	if len(got) != 1 || got[0].ID != "u1#0" {
		t.Fatalf("before it ended Follow handed out %v, want u1", ids(got))
	}
}
