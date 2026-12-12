package core

import (
	"context"
	"log"
	"sync"
	"time"
)

type progressKey struct {
	source Mode
	id     string
}

// The first report starts a worker. Later reports for that title follow it
// even when a previous episode is still waiting on a cloud request.
type progressQueue struct {
	mu      sync.Mutex
	pending map[progressKey][]ProgressReport
}

func (q *progressQueue) push(p ProgressReport) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending == nil {
		q.pending = make(map[progressKey][]ProgressReport)
	}
	k := progressKey{p.Source, p.ID}
	items, active := q.pending[k]
	if !active {
		q.pending[k] = nil
		return true
	}
	if n := len(items); n > 0 {
		last := items[n-1]
		if !last.Flush && !last.Finished && last.SessionID == p.SessionID && last.EpisodeIndex == p.EpisodeIndex && last.Ref == p.Ref {
			items[n-1] = p
			return false
		}
	}
	q.pending[k] = append(items, p)
	return false
}

func (q *progressQueue) drain(a adapter, p ProgressReport) {
	k := progressKey{p.Source, p.ID}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		var err error
		if h, ok := a.(*hongguoMode); ok {
			err = h.report(ctx, p, true)
		} else {
			err = a.Report(ctx, p)
		}
		cancel()
		if err != nil {
			log.Printf("progress: %s report failed (%T)", p.Source, err)
		}
		q.mu.Lock()
		items := q.pending[k]
		if len(items) == 0 {
			delete(q.pending, k)
			q.mu.Unlock()
			return
		}
		p = items[0]
		items[0] = ProgressReport{}
		q.pending[k] = items[1:]
		q.mu.Unlock()
	}
}
