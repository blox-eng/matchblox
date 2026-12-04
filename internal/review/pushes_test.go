package review

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The record keeps, for each checkout and branch, the push tried last.
func TestRecordPushKeepsTheLastPerCheckoutAndBranch(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for _, p := range []Push{
		{Procs: []int{1}, Dir: "/work/a", Branch: "feat", Head: "1111111", At: at},
		{Procs: []int{2}, Dir: "/work/b", Branch: "feat", Head: "2222222", At: at},
		{Procs: []int{3}, Dir: "/work/a", Branch: "feat", Head: "3333333", At: at.Add(time.Minute)},
	} {
		if err := RecordPush(root, p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Pushes(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Dir != "/work/b" || got[1].Procs[0] != 3 || got[1].Head != "3333333" {
		t.Fatalf("pushes %+v, want b's, then a's by %%3", got)
	}
	if err := ForgetPushes(root, []string{"/work/a"}); err != nil {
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
	if err := RecordPush(root, Push{Procs: []int{1}, Dir: "/work/a", Branch: "feat"}); err != nil {
		t.Fatalf("a push after a bad file: %v", err)
	}
	if ps, err := Pushes(root); err != nil || len(ps) != 1 || ps[0].Dir != "/work/a" {
		t.Fatalf("pushes %+v, %v: want the new push alone", ps, err)
	}
	if _, err := os.Stat(filepath.Join(root, pushesFile+".bad")); err != nil {
		t.Fatalf("the bad file was not kept aside: %v", err)
	}
}
