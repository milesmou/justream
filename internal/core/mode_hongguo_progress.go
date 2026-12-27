package core

import (
	"context"
	"errors"
	"time"

	"douyin/internal/hg"
)

// Progress upload and cloud-sync timing bounds (vars so tests can shorten them).
var (
	hgUploadEvery        = 15 * time.Second
	hgUploadRetryDelay   = 15 * time.Second
	hgCloudSyncTTL       = 45 * time.Second
	hgCloudHydrateBudget = 3 * time.Second
)

const hgUploadMaxRetries = 5

func hgCooldownWait(acct hgAccount) time.Duration {
	type cooldownReporter interface {
		ReportCooldownRemaining() time.Duration
	}
	if cr, ok := acct.(cooldownReporter); ok {
		if rem := cr.ReportCooldownRemaining(); rem > 0 {
			return rem + time.Second
		}
	}
	return hgUploadRetryDelay
}

func (h *hongguoMode) schedulePendingUploadLocked(delay time.Duration) {
	if h.closed || len(h.pendingUpload) == 0 {
		return
	}
	if delay < 10*time.Millisecond {
		delay = 10 * time.Millisecond
	}
	if h.uploadTimer != nil {
		h.uploadTimer.Stop()
	}
	h.uploadTimer = time.AfterFunc(delay, func() {
		h.drainPendingUploads()
	})
}

func (h *hongguoMode) drainPendingUploads() {
	for {
		if !h.signedIn() {
			return
		}
		now := time.Now()
		var (
			picked   hgPendingProgress
			hasPick  bool
			nextWait time.Duration
		)
		h.mu.Lock()
		if h.closed || h.uploadDone != nil || len(h.pendingUpload) == 0 {
			h.mu.Unlock()
			return
		}
		for id, item := range h.pendingUpload {
			key := id + "/" + item.progress.EpisodeID
			last := h.lastUpload[key]
			if !item.urgent && !last.IsZero() && now.Sub(last) < hgUploadEvery {
				rem := hgUploadEvery - now.Sub(last)
				if nextWait == 0 || rem < nextWait {
					nextWait = rem
				}
				continue
			}
			picked = item
			hasPick = true
			delete(h.pendingUpload, id)
			h.lastUpload[key] = now
			h.uploadDone = make(chan struct{})
			break
		}
		if !hasPick {
			if nextWait > 0 {
				h.schedulePendingUploadLocked(nextWait)
			}
			h.mu.Unlock()
			return
		}
		parentCtx := h.uploadCtx
		if parentCtx == nil {
			parentCtx = context.Background()
		}
		h.mu.Unlock()

		ctx, cancel := context.WithTimeout(parentCtx, 15*time.Second)
		err := h.acct.UploadCloudProgress(ctx, picked.progress)
		cancel()

		h.mu.Lock()
		close(h.uploadDone)
		h.uploadDone = nil
		if err != nil {
			if _, newer := h.pendingUpload[picked.progress.Series.ID]; !newer {
				h.pendingUpload[picked.progress.Series.ID] = picked
			}
			if errors.Is(err, hg.ErrReportCooling) {
				h.schedulePendingUploadLocked(hgCooldownWait(h.acct))
			} else if h.uploadRetries < hgUploadMaxRetries {
				delay := min(hgUploadRetryDelay<<min(h.uploadRetries, 3), 5*time.Minute)
				h.uploadRetries++
				h.schedulePendingUploadLocked(delay)
			}
			h.mu.Unlock()
			return
		}
		h.uploadRetries = 0
		more := len(h.pendingUpload) > 0
		h.mu.Unlock()
		if !more {
			return
		}
	}
}

// Report keeps the progress in the local history on disk immediately, and
// uploads it to the account when signed in, retaining and retrying any
// progress skipped by throttle or cooldown (#505).
func (h *hongguoMode) Report(ctx context.Context, r ProgressReport) error {
	return h.report(ctx, r, false)
}

// Queued reports must finish the ordered local write without waiting for cloud I/O.
func (h *hongguoMode) report(ctx context.Context, r ProgressReport, queued bool) error {
	// Android identifies the playing episode even after the catalog cache was evicted.
	s, _ := h.series.get(r.ID)
	s.ID = r.ID
	eps, cached := h.episodes.get(r.ID)
	if !cached && r.EpisodeID == "" {
		var err error
		s, eps, err = h.seriesAndEpisodes(ctx, r.ID)
		if err != nil {
			return err
		}
	}
	count := r.Card.TotalEpisodes
	ep := hg.Episode{ID: r.EpisodeID}
	if len(eps) > 0 {
		count = len(eps)
	}
	if r.EpisodeIndex < 0 || (count > 0 && r.EpisodeIndex >= count) {
		return errBadRequest("无效的分集序号")
	}
	if len(eps) > 0 {
		ep = eps[r.EpisodeIndex]
		if r.EpisodeID != "" && r.EpisodeID != ep.ID {
			return errBadRequest("分集 ID 与序号不匹配")
		}
	} else if ep.ID == "" {
		return errBadRequest("缺少分集 ID")
	}
	if s.Title == "" {
		s.Title = r.Card.Title
	}
	if s.CoverURL == "" {
		s.CoverURL = rawCover(r.Card.Cover)
	}
	if s.EpisodeCount <= 0 || len(eps) > 0 {
		s.EpisodeCount = count
	}
	if ep.Index <= 0 {
		ep.Index = r.EpisodeIndex + 1
	}
	dur := adaptFirstDur(time.Duration(r.DurationSec)*time.Second, ep.Duration)
	ep.Duration = dur
	var err error
	pos := time.Duration(r.PositionSec) * time.Second
	uploadPos := pos
	if r.Finished && uploadPos <= 0 && dur > 0 {
		uploadPos = dur
	}
	if r.Finished && r.EpisodeIndex == count-1 {
		err = h.hist.RecordFinishedSeries(s, ep)
	} else {
		err = h.hist.RecordProgress(s, ep, uploadPos)
		if err == nil && r.Finished {
			err = h.hist.FinishEpisode(s.ID, ep)
		}
	}
	if err != nil {
		return err
	}
	h.hist.SetListedEpisodes(s.ID, hg.EpisodeTotal(eps))
	if !h.signedIn() || (uploadPos <= 0 && !r.Finished) {
		return nil
	}
	now := time.Now()
	bookType := hg.BookTypeForContent(ep.ContentType)
	if bookType == 0 {
		bookType = hg.BookTypeForContent(s.ContentType)
	}
	p := hg.CloudProgress{
		Series: s, EpisodeID: ep.ID, EpisodeIndex: ep.Index, Position: uploadPos,
		Duration: dur, UpdatedAt: now,
		EpisodeCount: s.EpisodeCount, BookType: bookType,
	}
	urgent := r.Finished || r.Flush
	key := s.ID + "/" + ep.ID
	h.mu.Lock()
	h.uploadRetries = 0
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	if queued {
		h.pendingUpload[s.ID] = hgPendingProgress{progress: p, urgent: urgent}
		if h.uploadDone == nil {
			h.schedulePendingUploadLocked(10 * time.Millisecond)
		}
		h.mu.Unlock()
		return nil
	}
	last := h.lastUpload[key]
	throttled := !urgent && !last.IsZero() && now.Sub(last) < hgUploadEvery
	if throttled || h.uploadDone != nil {
		h.pendingUpload[s.ID] = hgPendingProgress{progress: p, urgent: urgent}
		wait := hgUploadRetryDelay
		if throttled {
			wait = hgUploadEvery - now.Sub(last)
		} else if urgent {
			wait = 10 * time.Millisecond
		}
		h.schedulePendingUploadLocked(wait)
		h.mu.Unlock()
		return nil
	}
	delete(h.pendingUpload, s.ID)
	h.lastUpload[key] = now
	h.uploadDone = make(chan struct{})
	h.mu.Unlock()

	err = h.acct.UploadCloudProgress(ctx, p)

	h.mu.Lock()
	close(h.uploadDone)
	h.uploadDone = nil
	if err != nil {
		if _, newer := h.pendingUpload[s.ID]; !newer {
			h.pendingUpload[s.ID] = hgPendingProgress{progress: p, urgent: urgent}
		}
		if errors.Is(err, hg.ErrReportCooling) {
			h.schedulePendingUploadLocked(hgCooldownWait(h.acct))
		} else {
			h.uploadRetries = 1
			h.schedulePendingUploadLocked(hgUploadRetryDelay)
		}
	} else if len(h.pendingUpload) > 0 {
		h.schedulePendingUploadLocked(10 * time.Millisecond)
	}
	h.mu.Unlock()
	return err
}
