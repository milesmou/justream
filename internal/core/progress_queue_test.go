package core

import (
	"context"
	"slices"
	"testing"
)

type progressRecorder struct {
	adapter
	reports []int
}

func (a *progressRecorder) Report(_ context.Context, p ProgressReport) error {
	a.reports = append(a.reports, p.PositionSec)
	return nil
}

func TestProgressQueuePreservesBoundaries(t *testing.T) {
	var q progressQueue
	first := ProgressReport{ID: "series", Source: ModeHongguo}
	if !q.push(first) {
		t.Fatal("missing worker")
	}
	p := first
	var want = []int{0}
	for i := 1; i <= 1000; i++ {
		p.PositionSec = i
		p.Flush = i%10 == 0
		p.Finished = i%20 == 0
		if q.push(p) {
			t.Fatal("duplicate worker")
		}
		if p.Flush {
			want = append(want, i)
			p.EpisodeIndex++
		}
	}
	other := ProgressReport{ID: "other", Source: ModeHongguo}
	if !q.push(other) {
		t.Fatal("unrelated title blocked")
	}
	a := new(progressRecorder)
	q.drain(a, first)
	if !slices.Equal(a.reports, want) {
		t.Fatalf("reports: %v", a.reports)
	}
	q.drain(a, other)
	if len(q.pending) != 0 {
		t.Fatal("queue leaked")
	}
}
