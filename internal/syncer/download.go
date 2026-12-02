package syncer

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ncsync/internal/dav"
)

func (s *Syncer) fetchResumable(ctx context.Context, e dav.Entry, dst string, candidates []partialCandidate) error {
	scope, err := s.resumeScope()
	if err != nil {
		return err
	}
	var p *partialFile
	h, want := s.hasher(e)
	for _, c := range candidates {
		if !manifestMatches(c.manifest, scope, e) {
			if err := removeCandidate(c); err != nil {
				return err
			}
			continue
		}
		hTry, wantTry := s.hasher(e)
		bp := s.bufPool.Get().(*[]byte)
		p, err = openPartial(ctx, c, e, hTry, wantTry, *bp)
		s.bufPool.Put(bp)
		if err == nil {
			h, want = hTry, wantTry
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.Contains(err.Error(), "SHA256 mismatch") || strings.Contains(err.Error(), "shorter than checkpoint") || strings.Contains(err.Error(), "missing") {
			if rerr := removeCandidate(c); rerr != nil {
				return errors.Join(err, rerr)
			}
			continue
		}
		return err
	}
	if p != nil {
		for _, c := range candidates {
			if c.metaPath != p.candidate.metaPath {
				if err := removeCandidate(c); err != nil {
					return fmt.Errorf("remove superseded partial: %w", err)
				}
			}
		}
	}
	if p == nil && len(candidates) > 0 {
		s.log.Debug("discarded invalid resume checkpoints", "path", e.Path)
	}
	if p != nil && p.written == e.Size {
		if h != nil && hex.EncodeToString(h.Sum(nil)) != want {
			return errors.Join(errors.New("checksum mismatch in complete partial"), p.remove())
		}
		return s.publishPartial(e, dst, p)
	}

	tag, _ := dav.StrongETag(e.HTTPETag)
	opt := dav.DownloadOptions{ETag: tag}
	if p != nil {
		opt = dav.DownloadOptions{Offset: p.committed, ETag: p.candidate.manifest.ETag}
	}
	resp, err := s.dav.OpenDownload(ctx, e.Path, opt)
	if err != nil {
		if p != nil {
			if errors.Is(err, dav.ErrInvalidEncoding) {
				err = errors.Join(err, p.remove())
			} else {
				err = errors.Join(err, p.close())
			}
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }() // Read-only body; copy/validation errors determine success.
	if resp.StatusCode == http.StatusPreconditionFailed || resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		if p != nil {
			return errors.Join(&dav.StatusError{Method: "GET", Path: e.Path, Code: resp.StatusCode, Status: resp.Status}, p.remove())
		}
		return &dav.StatusError{Method: "GET", Path: e.Path, Code: resp.StatusCode, Status: resp.Status}
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		if p != nil {
			return errors.Join(&dav.StatusError{Method: "GET", Path: e.Path, Code: resp.StatusCode, Status: resp.Status}, p.close())
		}
		return &dav.StatusError{Method: "GET", Path: e.Path, Code: resp.StatusCode, Status: resp.Status}
	}
	if resp.StatusCode == http.StatusPartialContent {
		if p == nil {
			return errors.New("unsolicited 206 response for offset-zero download")
		}
		if resp.ETag != p.candidate.manifest.ETag {
			return errors.Join(errors.New("resume response ETag changed or is missing"), p.remove())
		}
		cr := resp.ContentRange
		if cr == nil || cr.Start != p.committed || cr.End != e.Size-1 || cr.Total != e.Size {
			return errors.Join(fmt.Errorf("invalid Content-Range for %q at offset %d", e.Path, p.committed), p.close())
		}
		remaining := e.Size - p.committed
		if resp.ContentLength >= 0 && resp.ContentLength != remaining {
			return errors.Join(fmt.Errorf("range Content-Length %d, expected %d", resp.ContentLength, remaining), p.close())
		}
	} else {
		if resp.ETag == "" {
			if p != nil {
				if err := p.remove(); err != nil {
					return err
				}
			}
			return s.consumeDisposableResponse(ctx, e, dst, resp)
		}
		if resp.ETag != tag {
			if p != nil {
				return errors.Join(errors.New("download response ETag differs from listed strong ETag"), p.remove())
			}
			return errors.New("download response ETag differs from listed strong ETag")
		}
		if resp.ContentLength >= 0 && resp.ContentLength != e.Size {
			if p != nil {
				return errors.Join(fmt.Errorf("full Content-Length %d, expected %d", resp.ContentLength, e.Size), p.remove())
			}
			return fmt.Errorf("full Content-Length %d, expected %d", resp.ContentLength, e.Size)
		}
		if p == nil {
			p, err = makePartial(ctx, filepath.Dir(dst), scope, e, h, want)
			if err != nil {
				return err
			}
		} else {
			freshHash, _ := s.hasher(e)
			if err := p.reset(freshHash); err != nil {
				return errors.Join(err, p.close())
			}
			s.log.Debug("server ignored Range; restarted from zero", "path", e.Path)
		}
	}
	return s.copyPartialResponse(ctx, e, dst, p, resp.Body)
}

func (s *Syncer) consumeDisposableResponse(ctx context.Context, e dav.Entry, dst string, resp *dav.DownloadResponse) error {
	if resp.StatusCode != http.StatusOK {
		return &dav.StatusError{Method: "GET", Path: e.Path, Code: resp.StatusCode, Status: resp.Status}
	}
	if resp.ContentLength >= 0 && e.Size >= 0 && resp.ContentLength != e.Size {
		return fmt.Errorf("full Content-Length %d, expected %d", resp.ContentLength, e.Size)
	}
	tmp := tempName(dst)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	h, want := s.hasher(e)
	var w io.Writer = f
	if h != nil {
		w = io.MultiWriter(f, h)
	}
	bp := s.bufPool.Get().(*[]byte)
	n, copyErr := io.CopyBuffer(w, resp.Body, *bp)
	s.bufPool.Put(bp)
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr == nil && ctx.Err() != nil {
		copyErr = ctx.Err()
	}
	if copyErr == nil && e.Size >= 0 && n != e.Size {
		copyErr = fmt.Errorf("size mismatch: got %d bytes, expected %d", n, e.Size)
	}
	if copyErr == nil && h != nil && hex.EncodeToString(h.Sum(nil)) != want {
		copyErr = errors.New("checksum mismatch")
	}
	s.run.bytes.Add(n)
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	return s.publishDisposable(e, dst, tmp, n)
}

func (s *Syncer) copyPartialResponse(ctx context.Context, e dav.Entry, dst string, p *partialFile, body io.Reader) error {
	bp := s.bufPool.Get().(*[]byte)
	defer s.bufPool.Put(bp)
	sinceCheckpoint := int64(0)
	finishErr := func(err error, discard, preserve bool) error {
		if discard {
			return errors.Join(err, p.remove())
		}
		if preserve {
			if cpErr := p.preserve(); cpErr != nil {
				err = errors.Join(err, cpErr)
			}
		}
		if closeErr := p.close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
		return err
	}
	for p.written < p.size {
		if err := ctx.Err(); err != nil {
			return finishErr(err, false, true)
		}
		limit := int64(len(*bp))
		if remaining := p.size - p.written; remaining < limit {
			limit = remaining
		}
		n, readErr := body.Read((*bp)[:int(limit)])
		if n > 0 {
			before := p.written
			writeErr := p.write((*bp)[:n])
			written := p.written - before
			s.run.bytes.Add(written)
			sinceCheckpoint += written
			if writeErr != nil {
				return finishErr(writeErr, false, false)
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				if p.written != p.size {
					return finishErr(io.ErrUnexpectedEOF, false, true)
				}
				break
			}
			return finishErr(readErr, false, true)
		}
		if n == 0 {
			continue
		}
		if sinceCheckpoint >= partialCheckpointBytes && p.written < p.size {
			if err := p.checkpoint(false); err != nil {
				return finishErr(err, false, false)
			}
			sinceCheckpoint = 0
		}
	}
	var probe [1]byte
	for {
		if err := ctx.Err(); err != nil {
			return finishErr(err, false, true)
		}
		n, err := body.Read(probe[:])
		if n > 0 {
			return finishErr(errors.New("response body exceeds expected size"), true, false)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return finishErr(err, false, true)
		}
	}
	if p.written != p.size {
		return finishErr(io.ErrUnexpectedEOF, false, true)
	}
	if p.serverHash != nil && hex.EncodeToString(p.serverHash.Sum(nil)) != p.want {
		return finishErr(errors.New("checksum mismatch"), true, false)
	}
	if err := p.checkpoint(true); err != nil {
		return finishErr(err, false, false)
	}
	return s.publishPartial(e, dst, p)
}

func (s *Syncer) publishPartial(e dav.Entry, dst string, p *partialFile) error {
	if p.f != nil {
		if err := p.close(); err != nil {
			return err
		}
		p.f = nil
	}
	if e.MTime > 0 {
		t := time.Unix(e.MTime, 0)
		if err := os.Chtimes(p.candidate.payloadPath(), t, t); err != nil {
			return err
		}
	}
	if err := os.Rename(p.candidate.payloadPath(), dst); err != nil {
		return err
	}
	if err := s.st.Put(e); err != nil {
		return err
	}
	s.run.files.Add(1)
	if err := removeCandidate(p.candidate); err != nil {
		return fmt.Errorf("remove completed partial metadata: %w", err)
	}
	s.log.Debug("downloaded", "path", e.Path, "bytes", p.network, "resume_offset", p.resumeOffset, "expected", e.Size)
	return nil
}

func (s *Syncer) publishDisposable(e dav.Entry, dst, tmp string, n int64) error {
	if e.MTime > 0 {
		t := time.Unix(e.MTime, 0)
		_ = os.Chtimes(tmp, t, t)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := s.st.Put(e); err != nil {
		return err
	}
	s.run.files.Add(1)
	s.log.Debug("downloaded", "path", e.Path, "bytes", n)
	return nil
}
