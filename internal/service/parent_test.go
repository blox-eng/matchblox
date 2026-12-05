//go:build !ios

package service

import (
	"math"
	"testing"
)

func TestAPidOutOfRangeNamesNoProcess(t *testing.T) {
	for _, pid := range []int{0, -1, math.MaxInt32 + 1} {
		if _, ok := parentOf(pid); ok {
			t.Errorf("parentOf(%d) ok, want no process", pid)
		}
		if _, ok := startOf(pid); ok {
			t.Errorf("startOf(%d) ok, want no process", pid)
		}
	}
}
