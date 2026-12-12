package hg

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHistoryEpisodeTransitions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s, err := NewHistoryStore(path)
	if err != nil {
		t.Fatal(err)
	}
	writes := 0
	s.writeFn = func(path string, data []byte) error { writes++; return atomicWriteFile(path, data) }
	series := Series{ID: "series", EpisodeCount: 2}
	first := Episode{ID: "first", Index: 1}
	last := Episode{ID: "last", Index: 2}
	for i := 1; i <= 50; i++ {
		if err := s.RecordProgress(series, first, time.Duration(i)*time.Second); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordFinishedSeries(series, last); err != nil {
			t.Fatal(err)
		}
	}
	if writes != 100 {
		t.Fatalf("writes = %d", writes)
	}
	disk, err := NewHistoryStore(path)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := disk.Get(series.ID)
	if !ok || !entry.Finished || entry.EpisodeIndex != 2 || entry.Position != 0 || entry.Positions[first.ID] != 50*time.Second {
		t.Fatalf("bad resume: %+v", entry)
	}
}
