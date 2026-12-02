package panestream

import (
	"bytes"
	"testing"
)

func pushAll(r *Ring, chunks ...string) {
	for _, c := range chunks {
		r.Push([]byte(c))
	}
}

func TestRingResumes(t *testing.T) {
	r := NewRing(1 << 20)
	pushAll(r, "a", "b", "c")
	got, ok := r.Since(1)
	if !ok || len(got) != 2 || got[0].Seq != 2 || string(got[0].Data) != "b" || got[1].Seq != 3 || string(got[1].Data) != "c" {
		t.Fatalf("Since(1) = %+v, %v; want chunks 2 and 3", got, ok)
	}
	if got, ok := r.Since(3); !ok || len(got) != 0 {
		t.Fatalf("Since(3) = %+v, %v; want none, ok", got, ok)
	}
}

func TestRingTooOld(t *testing.T) {
	r := NewRing(16)
	for range 10 {
		r.Push(bytes.Repeat([]byte("x"), 4))
	}
	if _, ok := r.Since(1); ok {
		t.Fatal("Since(1) resumed past chunks the ring dropped")
	}
	got, ok := r.Since(9)
	if !ok || len(got) != 1 || got[0].Seq != 10 {
		t.Fatalf("Since(9) = %+v, %v; want chunk 10", got, ok)
	}
}

func TestRingResetStartsOver(t *testing.T) {
	r := NewRing(1 << 20)
	pushAll(r, "a", "b", "c")
	r.Reset(7)
	if r.Seq() != 7 {
		t.Fatalf("Seq after Reset(7) = %d", r.Seq())
	}
	if _, ok := r.Since(2); ok {
		t.Fatal("Since(2) resumed across a reset")
	}
	if got, ok := r.Since(7); !ok || len(got) != 0 {
		t.Fatalf("Since(7) = %+v, %v; want none, ok", got, ok)
	}
	if seq := r.Push([]byte("d")); seq != 8 {
		t.Fatalf("Push after Reset(7) = %d, want 8", seq)
	}
}
