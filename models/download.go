// Package models downloads and caches the GGUF models the ASR backends use.
package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ProgressFunc receives download progress. done is the number of bytes
// received so far; total is the expected size, or 0 when unknown.
type ProgressFunc func(done, total int64)

// DownloadOptions configures a download.
type DownloadOptions struct {
	// SizeHint is the expected size when the server sends no Content-Length
	// (0 = unknown).
	SizeHint int64
	// SHA256 is the expected hash of the whole file, hex. When empty and the
	// server reports a SHA-256 ETag (Hugging Face does for LFS files), that
	// hash is verified instead.
	SHA256 string
	// Progress may be nil.
	Progress ProgressFunc
}

// progressStep is the minimum number of bytes between progress calls.
const progressStep = 256 << 10

// Download fetches url into dest atomically. total is Content-Length when the
// server sends it, else sizeHint (0 = unknown). progress may be nil.
func Download(ctx context.Context, url, dest string, sizeHint int64, progress ProgressFunc) (int64, error) {
	return DownloadTo(ctx, url, dest, DownloadOptions{SizeHint: sizeHint, Progress: progress})
}

// DownloadTo fetches url into dest atomically, resuming a partial file when
// the server supports ranges, and verifies the file's SHA-256 when one is
// known. A file that fails verification is removed, never renamed into dest.
func DownloadTo(ctx context.Context, url, dest string, opts DownloadOptions) (int64, error) {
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
	if offset > 0 && opts.SizeHint > 0 && offset >= opts.SizeHint {
		if err := os.Rename(part, dest); err != nil {
			return 0, err
		}
		report(opts.Progress, offset, opts.SizeHint)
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

	// A SHA-256 ETag (Hugging Face's LFS files) proves the file's contents.
	expected := strings.ToLower(opts.SHA256)
	if expected == "" {
		expected = sha256ETag(resp.Header.Get("X-Linked-Etag"))
	}
	if expected == "" {
		expected = sha256ETag(resp.Header.Get("Etag"))
	}

	var h hash.Hash
	if expected != "" {
		h = sha256.New()
		// A resumed file is hashed from its start before the new bytes.
		if offset > 0 {
			if err := hashFile(h, part); err != nil {
				return 0, err
			}
		}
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

	total := opts.SizeHint
	if resp.ContentLength >= 0 {
		total = offset + resp.ContentLength
	}
	var w io.Writer = f
	if h != nil {
		w = io.MultiWriter(f, h)
	}
	pw := &progressWriter{w: w, fn: opts.Progress, done: offset, total: total, last: offset}
	n, err := io.Copy(pw, resp.Body)
	written += n
	report(opts.Progress, written, total)
	if err != nil {
		if ctx.Err() != nil {
			return written, ctx.Err()
		}
		return written, err
	}
	if resp.ContentLength >= 0 && written != total {
		return written, fmt.Errorf("download %s: got %d bytes, want %d", url, written, total)
	}
	if expected != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, expected) {
			return written, fmt.Errorf("download %s: sha256 mismatch (got %s, want %s)", url, got, expected)
		}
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

// sha256ETag reads a sha256 out of an ETag value, "" when it is not one.
func sha256ETag(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "W/")
	v = strings.Trim(v, `"`)
	if len(v) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(v); err != nil {
		return ""
	}
	return strings.ToLower(v)
}

func hashFile(h hash.Hash, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(h, f)
	return err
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
