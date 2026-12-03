package proto

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/review"
)

const reviewVector = "../../testdata/phone/review.json"

// TestReviewWireMatchesTheVector pins the review bodies Go sends and Pocket
// reads: the cards of a snapshot, a review: read, a review-comments read,
// and the acts Pocket sends. Compared as decoded values, so either side may
// order its keys.
func TestReviewWireMatchesTheVector(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)
	kept := review.Comment{File: "api/limits.go", Line: 42, Side: "new", Code: "\treturn nil", Text: "Say which file failed.", Head: "3f9a2c1d", At: at}
	for_ := ReviewFor{Branch: "api-fix", Remote: "origin", URL: "t:0a1b2c3d4e5f60718293a4b5", Over: "9e8d7c6b"}
	bodies := []struct {
		kind string
		body any
	}{
		{"snapshot", PhoneState{
			Host: "build-box", At: at, Sessions: []PhoneSession{},
			Reviews: []PhoneReview{{ID: "a1b2c3d4e5f6", Number: 3, Pane: "%3", Name: "api-fix", Branch: "api-fix", Head: "3f9a2c1d",
				State: "waits", Commits: 3, Files: 4, Added: 212, Removed: 38, Why: []string{"ci", "secrets"}}},
			Proposals: []PhoneProposal{{ID: "p1", Rule: "Name the file and the reason when a file is skipped.", Slug: "name-skipped-files",
				Comments: []string{"Skipped with no word.", "Say which file and why.", "Name the file and the reason."}}},
		}},
		{"review", ReviewRead{Dir: "t:9f8e7d6c5b4a39281706f5e4", Against: "main", Review: review.Review{
			Session: "api-fix", Repo: "acme/api", Branch: "api-fix", Base: "1a2b3c4d", Head: "3f9a2c1d", Upstream: "origin/api-fix",
			Commits: []review.Commit{{Hash: "3f9a2c1d", Subject: "limits: say which file failed"}},
			Files: []review.File{
				{Old: "api/limits.go", New: "api/limits.go", Status: "modified", OldMode: 0o100644, NewMode: 0o100644, Added: 2, Removed: 1,
					Hunks: []review.Hunk{{OldStart: 40, NewStart: 40, Func: "func check(path string) error {", Lines: []review.Line{
						{Kind: "ctx", Old: 40, New: 40, Text: "\tif err != nil {", Marks: []review.Span{}},
						{Kind: "del", Old: 41, Text: "\t\treturn err", Marks: []review.Span{{From: 8, To: 11}}},
						{Kind: "add", New: 41, Text: "\t\treturn fmt.Errorf(\"%s: %w\", path, err)", Marks: []review.Span{{From: 8, To: 39}}},
						{Kind: "add", New: 42, Text: "\treturn nil", NoEOL: true, Marks: []review.Span{}},
					}}}},
				{Old: "assets/logo.png", New: "assets/logo.png", Status: "modified", Binary: true, Hunks: []review.Hunk{}},
				{New: "limits/big.json", Status: "added", TooLarge: true, Added: 48210, Hunks: []review.Hunk{}},
			},
		}}},
		{"comments", ReviewComments{Unsent: []review.Comment{kept}, For: &for_,
			Sent: []review.Entry{{Repo: "acme/api", Branch: "api-fix", Head: "2e1d0c9b", Files: []string{"api/limits.go"},
				Comments: []review.Comment{kept}, Kind: "send", At: at}}}},
		{"act-comment", ReviewAct{Head: "3f9a2c1d", Dir: "t:9f8e7d6c5b4a39281706f5e4",
			Comment: &review.Comment{File: "api/limits.go", Line: 42, Side: "new", Code: "\treturn nil", Text: "Say which file failed."}}},
		{"act-discard", ReviewAct{Head: "3f9a2c1d", Dir: "t:9f8e7d6c5b4a39281706f5e4", Typed: "yes"}},
		{"act-ok", ReviewAct{Head: "3f9a2c1d", Dir: "t:9f8e7d6c5b4a39281706f5e4", ReviewFor: for_}},
	}

	type entry struct {
		Kind string          `json:"kind"`
		JSON json.RawMessage `json:"json"`
	}
	if *update {
		var entries []entry
		for _, b := range bodies {
			raw, err := json.Marshal(b.body)
			if err != nil {
				t.Fatal(err)
			}
			entries = append(entries, entry{Kind: b.kind, JSON: raw})
		}
		out, err := json.MarshalIndent(entries, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(reviewVector, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := os.ReadFile(reviewVector)
	if err != nil {
		t.Fatalf("read the vector (run with -update to write it): %v", err)
	}
	var entries []entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(bodies) {
		t.Fatalf("vector has %d entries, want %d; run with -update if the change is meant", len(entries), len(bodies))
	}
	for i, b := range bodies {
		e := entries[i]
		if e.Kind != b.kind {
			t.Errorf("entry %d kind = %q, want %q", i, e.Kind, b.kind)
			continue
		}
		got := reflect.New(reflect.TypeOf(b.body))
		if err := json.Unmarshal(e.JSON, got.Interface()); err != nil {
			t.Errorf("%s: %v", e.Kind, err)
			continue
		}
		if !reflect.DeepEqual(got.Elem().Interface(), b.body) {
			t.Errorf("%s decodes to %+v, want %+v; run with -update if the change is meant", e.Kind, got.Elem().Interface(), b.body)
		}
	}
}
