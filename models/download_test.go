package models

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type progressCall struct {
	done, total int64
}

func recordProgress(calls *[]progressCall) ProgressFunc {
	return func(done, total int64) {
		*calls = append(*calls, progressCall{done, total})
	}
}

func checkProgress(t *testing.T, calls []progressCall) {
	t.Helper()
	if len(calls) == 0 {
		t.Fatal("no progress calls")
	}
	var prev int64
	for i, c := range calls {
		if c.done < prev {
			t.Fatalf("progress %d went backwards: %d after %d", i, c.done, prev)
		}
		if c.total > 0 && c.done > c.total {
			t.Fatalf("progress %d: done %d exceeds total %d", i, c.done, c.total)
		}
		prev = c.done
	}
}

func payloadOf(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s exists (err %v)", path, err)
	}
}

func TestDownload(t *testing.T) {
	payload := payloadOf(1 << 20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "nested", "model.gguf")
	var calls []progressCall
	n, err := Download(context.Background(), srv.URL, dest, 0, recordProgress(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("wrote %d bytes, want %d", n, len(payload))
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("downloaded content differs")
	}
	mustNotExist(t, dest+".part")
	checkProgress(t, calls)
	last := calls[len(calls)-1]
	if last.done != int64(len(payload)) || last.total != int64(len(payload)) {
		t.Fatalf("final progress = %+v, want done=total=%d", last, len(payload))
	}
	if len(calls) < 3 {
		t.Fatalf("only %d progress calls for a 1 MiB download", len(calls))
	}
}

func TestDownloadUnknownLength(t *testing.T) {
	payload := payloadOf(600 << 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush() // headers first: no Content-Length
		w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	sizeHint := int64(len(payload))
	var calls []progressCall
	n, err := Download(context.Background(), srv.URL, dest, sizeHint, recordProgress(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if n != sizeHint {
		t.Fatalf("wrote %d bytes, want %d", n, sizeHint)
	}
	checkProgress(t, calls)
	for i, c := range calls {
		if c.total != sizeHint {
			t.Fatalf("progress %d: total = %d, want sizeHint %d", i, c.total, sizeHint)
		}
	}
	if last := calls[len(calls)-1]; last.done != sizeHint {
		t.Fatalf("final progress done = %d, want %d", last.done, sizeHint)
	}
}

func TestDownloadHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	_, err := Download(context.Background(), srv.URL, dest, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want one mentioning 404", err)
	}
	mustNotExist(t, dest)
	mustNotExist(t, dest+".part")
}

func TestDownloadCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := make([]byte, 16<<10)
		for {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(time.Millisecond)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	_, err := Download(ctx, srv.URL, dest, 0, func(done, total int64) {
		if done >= progressStep {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	mustNotExist(t, dest)
	mustNotExist(t, dest+".part")
}

// countingWriter counts the body bytes a handler serves.
type countingWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.n.Add(int64(n))
	return n, err
}

func TestDownloadResume(t *testing.T) {
	payload := payloadOf(700 << 10)
	half := len(payload) / 2

	var served atomic.Int64
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		cw := &countingWriter{ResponseWriter: w, n: &served}
		http.ServeContent(cw, r, "model.gguf", time.Time{}, bytes.NewReader(payload))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(dest+".part", payload[:half], 0o644); err != nil {
		t.Fatal(err)
	}

	var calls []progressCall
	n, err := Download(context.Background(), srv.URL, dest, int64(len(payload)), recordProgress(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("wrote %d bytes, want %d", n, len(payload))
	}
	<-done // the handler's last counter update may trail the client's last read
	if got := served.Load(); got != int64(len(payload)-half) {
		t.Fatalf("server served %d bytes, want %d (Range not honored)", got, len(payload)-half)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("resumed content differs")
	}
	mustNotExist(t, dest+".part")
	checkProgress(t, calls)
	if last := calls[len(calls)-1]; last.done != int64(len(payload)) || last.total != int64(len(payload)) {
		t.Fatalf("final progress = %+v, want done=total=%d", last, len(payload))
	}
}

func TestDownloadResumeIgnored(t *testing.T) {
	payload := payloadOf(300 << 10)
	half := len(payload) / 2

	var served atomic.Int64
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		n, _ := w.Write(payload)
		served.Add(int64(n))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(dest+".part", payload[:half], 0o644); err != nil {
		t.Fatal(err)
	}

	n, err := Download(context.Background(), srv.URL, dest, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("wrote %d bytes, want %d", n, len(payload))
	}
	<-done
	if got := served.Load(); got != int64(len(payload)) {
		t.Fatalf("server served %d bytes, want a full refetch of %d", got, len(payload))
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("content differs after restart")
	}
}

func TestDownloadCompletePart(t *testing.T) {
	payload := payloadOf(1000)
	dest := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(dest+".part", payload, 0o644); err != nil {
		t.Fatal(err)
	}

	var calls []progressCall
	// The URL must never be requested: the part file is already complete.
	n, err := Download(context.Background(), "http://127.0.0.1:1/never", dest, int64(len(payload)), recordProgress(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("wrote %d bytes, want %d", n, len(payload))
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("renamed content differs")
	}
	mustNotExist(t, dest+".part")
	if len(calls) != 1 || calls[0].done != int64(len(payload)) || calls[0].total != int64(len(payload)) {
		t.Fatalf("progress = %+v, want one call with done=total=%d", calls, len(payload))
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestDownloadVerifiesETag(t *testing.T) {
	payload := payloadOf(1 << 20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Linked-Etag", `"`+sha256Hex(payload)+`"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	if _, err := Download(context.Background(), srv.URL, dest, 0, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, payload) {
		t.Fatal("content differs")
	}
}

func TestDownloadRejectsBadChecksum(t *testing.T) {
	payload := payloadOf(1 << 20)
	corrupt := append([]byte(nil), payload...)
	corrupt[100] ^= 0xFF
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Linked-Etag", `"`+sha256Hex(payload)+`"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(corrupt)))
		w.Write(corrupt)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	if _, err := Download(context.Background(), srv.URL, dest, 0, nil); err == nil {
		t.Fatal("corrupt download did not fail")
	}
	mustNotExist(t, dest)
	mustNotExist(t, dest+".part")
}

func TestDownloadVerifiesExplicitSHA256OnResume(t *testing.T) {
	payload := payloadOf(1 << 20)
	half := len(payload) / 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes="+strconv.Itoa(half)+"-" {
			t.Errorf("range = %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes "+strconv.Itoa(half)+"-"+strconv.Itoa(len(payload)-1)+"/"+strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(payload[half:])
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(dest+".part", payload[:half], 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DownloadTo(context.Background(), srv.URL, dest, DownloadOptions{SHA256: sha256Hex(payload)}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("resumed content differs")
	}
}

func TestDownloadIgnoresNonSHA256ETag(t *testing.T) {
	payload := payloadOf(1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Etag", `"abc123"`)
		w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "model.gguf")
	if _, err := Download(context.Background(), srv.URL, dest, 0, nil); err != nil {
		t.Fatal(err)
	}
}
