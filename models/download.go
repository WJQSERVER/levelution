// Package models downloads and caches the GGUF models the ASR backends use.
package models

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// ProgressFunc receives download progress. done is the number of bytes
// received so far; total is the expected size, or 0 when unknown.
type ProgressFunc func(done, total int64)

// progressStep is the minimum number of bytes between progress calls.
const progressStep = 256 << 10

// Download fetches url into dest atomically. total is Content-Length when the
// server sends it, else sizeHint (0 = unknown). progress may be nil.
func Download(ctx context.Context, url, dest string, sizeHint int64, progress ProgressFunc) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, err
	}
	part := dest + ".part"

	var offset int64
	if fi, err := os.Stat(part); err == nil {
		offset = fi.Size()
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if offset > 0 && sizeHint > 0 && offset >= sizeHint {
		if err := os.Rename(part, dest); err != nil {
			return 0, err
		}
		report(progress, offset, sizeHint)
		return offset, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0 // the server ignored the Range request; start over
	case http.StatusPartialContent:
	default:
		return 0, fmt.Errorf("download %s: %s", url, resp.Status)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if offset == 0 {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_APPEND
	}

	written := offset
	complete := false
	defer func() {
		if !complete {
			os.Remove(part)
		}
	}()

	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	total := sizeHint
	if resp.ContentLength >= 0 {
		total = offset + resp.ContentLength
	}
	pw := &progressWriter{w: f, fn: progress, done: offset, total: total, last: offset}
	n, err := io.Copy(pw, resp.Body)
	written += n
	report(progress, written, total)
	if err != nil {
		if ctx.Err() != nil {
			return written, ctx.Err()
		}
		return written, err
	}
	if err := f.Close(); err != nil {
		return written, err
	}
	if err := os.Rename(part, dest); err != nil {
		return written, err
	}
	complete = true
	return written, nil
}

// progressWriter reports progress at most every progressStep bytes.
type progressWriter struct {
	w     io.Writer
	fn    ProgressFunc
	done  int64
	total int64
	last  int64
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.done += int64(n)
	if p.fn != nil && p.done-p.last >= progressStep {
		p.last = p.done
		report(p.fn, p.done, p.total)
	}
	return n, err
}

// report calls fn with done clamped to a known total.
func report(fn ProgressFunc, done, total int64) {
	if fn == nil {
		return
	}
	if total > 0 && done > total {
		done = total
	}
	fn(done, total)
}
