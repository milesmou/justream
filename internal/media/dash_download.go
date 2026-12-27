package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"douyin/internal/atomicfile"
)

// DownloadDASH saves a split-track DASH video (+ optional AAC audio) stream as
// a single muxed fMP4 file at dst, keeping complete fragments in dst.part so a
// later call with the same tracks resumes without re-downloading earlier segments.
func DownloadDASH(ctx context.Context, client *http.Client, headers map[string]string, src DASHSource, dst string, progress func(done, total time.Duration)) error {
	if strings.TrimSpace(dst) == "" {
		return errors.New("media: empty DASH download destination")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	src.ForceMuxedFMP4 = true
	p, err := newDASHPlan(ctx, client, &src, headers, nil)
	if err != nil {
		return err
	}
	if p.video == nil || p.video.sidx == nil || len(p.video.sidx.Refs) == 0 || p.video.sidx.Timescale == 0 {
		return errors.New("media: DASH video track has no indexed segments")
	}

	n := len(p.video.sidx.Refs)
	scale := float64(p.video.sidx.Timescale)
	segDur := func(idx int) time.Duration {
		return time.Duration(float64(p.video.cumDur[idx]) / scale * float64(time.Second))
	}
	total := segDur(n)
	if total <= 0 && src.Duration > 0 {
		total = src.Duration
	}

	init, err := p.muxedInit(total)
	if err != nil {
		return err
	}

	part := dst + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	next, end, err := muxedDownloadCheckpoint(f, init, n)
	if err != nil {
		return err
	}
	if err := f.Truncate(end); err != nil {
		return err
	}
	if _, err := f.Seek(end, io.SeekStart); err != nil {
		return err
	}
	if end == 0 {
		if _, err := f.Write(init); err != nil {
			return err
		}
	}
	if progress != nil && next > 0 {
		progress(segDur(next), total)
	}
	for i := next; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		frag, err := p.muxedSegment(ctx, i)
		if err != nil {
			return err
		}
		if _, err := f.Write(frag); err != nil {
			return err
		}
		if progress != nil {
			progress(segDur(i+1), total)
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return atomicfile.Rename(part, dst)
}

// Each muxed fragment is a moof and mdat pair. Ignore a torn final pair,
// leaving all earlier fragments intact and skipping their media requests.
func muxedDownloadCheckpoint(f *os.File, init []byte, total int) (next int, end int64, err error) {
	info, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	size := info.Size()
	prefix := make([]byte, int(min(size, int64(len(init)))))
	if _, err := f.ReadAt(prefix, 0); err != nil {
		return 0, 0, err
	}
	if !bytes.Equal(prefix, init[:len(prefix)]) {
		return 0, 0, errors.New("已有的下载片段和当前视频格式不一致")
	}
	if len(prefix) < len(init) {
		return 0, 0, nil
	}
	end = int64(len(init))
	for next < total && end < size {
		pos := end
		for _, kind := range []string{"moof", "mdat"} {
			var header [8]byte
			if size-pos < int64(len(header)) {
				return next, end, nil
			}
			if _, err := f.ReadAt(header[:], pos); err != nil {
				return 0, 0, err
			}
			boxSize := int64(binary.BigEndian.Uint32(header[:4]))
			if string(header[4:]) != kind || boxSize < int64(len(header)) {
				return 0, 0, errors.New("已有的下载片段损坏")
			}
			if boxSize > size-pos {
				return next, end, nil
			}
			pos += boxSize
		}
		end = pos
		next++
	}
	return next, end, nil
}
