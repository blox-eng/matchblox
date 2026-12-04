package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/filelock"
)

// The record keeps each push, oldest first, until its checkout is
// forgotten.
func TestRecordPushKeepsEachUntilItsCheckoutIsForgotten(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for _, p := range []Push{
		{Procs: []int{1}, Dir: "/work/a", Branch: "feat", Head: "1111111", At: at},
		{Procs: []int{2}, Dir: "/work/b", Branch: "feat", Head: "2222222", At: at},
		{Procs: []int{3}, Dir: "/work/a", Branch: "feat", Head: "3333333", At: at.Add(time.Minute)},
	} {
		if err := RecordPush(t.Context(), root, p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Pushes(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1].Dir != "/work/b" || got[2].Procs[0] != 3 || got[2].Head != "3333333" {
		t.Fatalf("pushes %+v, want a's, b's, then a's by 3", got)
	}
	if err := ForgetPushes(t.Context(), root, func(p Push) bool { return p.Dir == "/work/a" }); err != nil {
		t.Fatal(err)
	}
	if got, _ := Pushes(root); len(got) != 1 || got[0].Dir != "/work/b" {
		t.Fatalf("pushes %+v after a was forgotten, want b's alone", got)
	}
}

// A pushes file that does not parse is moved aside, and the next push is
// kept in a new one.
func TestACorruptPushesFileHeals(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, pushesFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Pushes(root); err == nil {
		t.Fatal("an empty pushes file reads as a list")
	}
	if err := RecordPush(t.Context(), root, Push{Procs: []int{1}, Dir: "/work/a", Branch: "feat"}); err != nil {
		t.Fatalf("a push after a bad file: %v", err)
	}
	if ps, err := Pushes(root); err != nil || len(ps) != 1 || ps[0].Dir != "/work/a" {
		t.Fatalf("pushes %+v, %v: want the new push alone", ps, err)
	}
	if _, err := os.Stat(filepath.Join(root, pushesFile+".bad")); err != nil {
		t.Fatalf("the bad file was not kept aside: %v", err)
	}
}

// Each head pushed from a checkout and branch is kept, the newest few:
// two sessions that share a checkout each own the head they pushed.
func TestRecordPushKeepsEachHeadTheNewestFew(t *testing.T) {
	root := t.TempDir()
	for i := range maxPushesPerBranch + 2 {
		if err := RecordPush(t.Context(), root, Push{Procs: []int{i + 2}, Dir: "/work/a", Branch: "feat", Head: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := RecordPush(t.Context(), root, Push{Procs: []int{99}, Dir: "/work/a", Branch: "feat", Head: "2"}); err != nil {
		t.Fatal(err)
	}
	got, err := Pushes(root)
	if err != nil {
		t.Fatal(err)
	}
	var heads []string
	for _, p := range got {
		heads = append(heads, p.Head)
	}
	if want := []string{"3", "4", "5", "2"}; !slices.Equal(heads, want) || got[len(got)-1].Procs[0] != 99 {
		t.Fatalf("heads %v (%+v), want %v, the last pushed again by 99", heads, got, want)
	}
}

// A record waits for the pushes lock no longer than its context.
func TestRecordPushWaitsForTheLockOnlyUntilItsContextEnds(t *testing.T) {
	root := t.TempDir()
	lock, err := filelock.Lock(filepath.Join(root, ".pushes.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := RecordPush(ctx, root, Push{Dir: "/work/a", Branch: "feat"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("RecordPush under a held lock: %v, want the deadline", err)
	}
}
