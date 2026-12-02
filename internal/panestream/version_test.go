package panestream

import "testing"

func TestStreams(t *testing.T) {
	for v, want := range map[string]bool{
		"3.2": true, "3.2a": true, "3.4": true, "3.10": true, "next-3.6": true, "master": true,
		"3.1c": false, "2.9": false, "none": false, "": false,
	} {
		if got := Streams(v); got != want {
			t.Errorf("Streams(%q) = %v, want %v", v, got, want)
		}
	}
}
