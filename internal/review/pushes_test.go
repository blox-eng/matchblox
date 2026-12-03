package review

import (
	"testing"
	"time"
)

// The record keeps, for each checkout and branch, the push tried last.
func TestRecordPushKeepsTheLastPerCheckoutAndBranch(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for _, p := range []Push{
		{Pane: "%1", Dir: "/work/a", Branch: "feat", Head: "1111111", At: at},
		{Pane: "%2", Dir: "/work/b", Branch: "feat", Head: "2222222", At: at},
		{Pane: "%3", Dir: "/work/a", Branch: "feat", Head: "3333333", At: at.Add(time.Minute)},
	} {
		if err := RecordPush(root, p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Pushes(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Dir != "/work/b" || got[1].Pane != "%3" || got[1].Head != "3333333" {
		t.Fatalf("pushes %+v, want b's, then a's by %%3", got)
	}
	if err := ForgetPushes(root, []string{"/work/a"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := Pushes(root); len(got) != 1 || got[0].Dir != "/work/b" {
		t.Fatalf("pushes %+v after a was forgotten, want b's alone", got)
	}
}
