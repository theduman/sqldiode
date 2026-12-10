package spin

import (
	"testing"
	"time"
)

func TestFrameTurns(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	for i := range len(frames) {
		seen[Frame(t0.Add(time.Duration(i)*Interval))] = true
	}
	if len(seen) != len(frames) {
		t.Fatalf("one interval apart, every frame should show once: %v", seen)
	}
	if Frame(t0) != Frame(t0.Add(Interval-time.Millisecond)) && Frame(t0) != Frame(t0.Add(time.Millisecond)) {
		t.Errorf("the frame changes only once per interval")
	}
}

func TestElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Millisecond:   "0.4s",
		12300 * time.Millisecond: "12.3s",
		125 * time.Second:        "2m05s",
	} {
		if got := Elapsed(d); got != want {
			t.Errorf("Elapsed(%v) = %q, want %q", d, got, want)
		}
	}
}
