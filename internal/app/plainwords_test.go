package app

import "testing"

func TestPlainWords(t *testing.T) {
	for in, want := range map[string]string{
		"1. **Should an invoice stop at the cap?**": "Should an invoice stop at the cap?",
		"↻ Next:** `/clear`, since the work is in":  "↻ Next:** /clear, since the work is in",
		"May I run `go clean -cache` to free it?":   "May I run go clean -cache to free it?",
		"1. Yes, and don't ask again":               "1. Yes, and don't ask again",
		"2 * 3 is 6, not *.go":                      "2 * 3 is 6, not *.go",
		"rm -rf build/**/cache and **/*.tmp":        "rm -rf build/**/cache and **/*.tmp",
		"x is 2**10, y is 3**2":                     "x is 2**10, y is 3**2",
		"":                                          "",
	} {
		if got := plainWords(in); got != want {
			t.Errorf("plainWords(%q) = %q, want %q", in, got, want)
		}
	}
}
