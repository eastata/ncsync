//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ncsync/internal/dav"
)

const largeStreamETag = `"large-stream-fixture-v1"`

// largeStreamSource serves deterministic bytes without retaining the payload.
type largeStreamSource struct {
	URL  string
	size int64

	server *httptest.Server

	mu               sync.Mutex
	requests         []int64
	interruptPending bool
	interruptAfter   int64
}

func newLargeStreamSource(t *testing.T, size int64) *largeStreamSource {
	t.Helper()
	if size < 0 {
		t.Fatalf("negative large-stream fixture size %d", size)
		return nil
	}

	source := &largeStreamSource{size: size}
	source.server = httptest.NewServer(http.HandlerFunc(source.serveHTTP))
	source.URL = source.server.URL
	t.Cleanup(source.server.Close)
	return source
}

// Reader returns a fresh reader over the requested suffix of the source.
// Invalid offsets produce an empty reader.
func (s *largeStreamSource) Reader(offset int64) io.Reader {
	if offset < 0 || offset > s.size {
		return &largeStreamReader{}
	}
	return &largeStreamReader{offset: offset, remaining: s.size - offset}
}

// InterruptOnce truncates exactly one subsequent valid GET after at most after
// bytes. The prefix is bounded by the response length.
func (s *largeStreamSource) InterruptOnce(after int64) {
	if after < 0 {
		after = 0
	}
	s.mu.Lock()
	s.interruptAfter = after
	s.interruptPending = true
	s.mu.Unlock()
}

// Requests returns the observed GET offsets; -1 denotes an unsupported Range.
func (s *largeStreamSource) Requests() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.requests...)
}

func (s *largeStreamSource) serveHTTP(w http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	offset := int64(0)
	rangeHeaders := request.Header.Values("Range")
	if len(rangeHeaders) > 1 {
		s.rejectRange(w)
		s.recordRequest(-1)
		return
	}
	rangeHeader := ""
	if len(rangeHeaders) == 1 {
		rangeHeader = rangeHeaders[0]
	}
	if rangeHeader != "" {
		var ok bool
		offset, ok = parseLargeStreamRange(rangeHeader)
		if !ok || offset >= s.size {
			s.rejectRange(w)
			s.recordRequest(-1)
			return
		}
	}
	s.recordRequest(offset)

	length := s.size - offset
	w.Header().Set("ETag", largeStreamETag)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	if rangeHeader != "" {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, s.size-1, s.size))
		w.WriteHeader(http.StatusPartialContent)
	}

	reader := s.Reader(offset)
	if after, interrupt := s.claimInterruption(); interrupt && after < length {
		reader = io.LimitReader(reader, after)
	}
	_, _ = io.Copy(w, reader)
}

func (s *largeStreamSource) rejectRange(w http.ResponseWriter) {
	w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", s.size))
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
}

func parseLargeStreamRange(value string) (int64, bool) {
	if !strings.HasPrefix(value, "bytes=") {
		return 0, false
	}
	spec := strings.TrimPrefix(value, "bytes=")
	if strings.ContainsAny(spec, "-,") {
		// A supported range is exactly one open-ended bytes=N- range.
		start, suffix, found := strings.Cut(spec, "-")
		if !found || suffix != "" || start == "" {
			return 0, false
		}
		offset, err := strconv.ParseInt(start, 10, 64)
		if err != nil || offset < 0 {
			return 0, false
		}
		for _, digit := range start {
			if digit < '0' || digit > '9' {
				return 0, false
			}
		}
		return offset, true
	}
	return 0, false
}

func (s *largeStreamSource) recordRequest(offset int64) {
	s.mu.Lock()
	s.requests = append(s.requests, offset)
	s.mu.Unlock()
}

func (s *largeStreamSource) claimInterruption() (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.interruptPending {
		return 0, false
	}
	s.interruptPending = false
	return s.interruptAfter, true
}

type largeStreamReader struct {
	offset    int64
	remaining int64
}

func (r *largeStreamReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > r.remaining {
		p = p[:int(r.remaining)]
	}
	for i := range p {
		position := uint64(r.offset + int64(i))
		p[i] = byte(position*29 + position/251 + 0x5a)
	}
	n := len(p)
	r.offset += int64(n)
	r.remaining -= int64(n)
	return n, nil
}

func TestLargeStreamSource(t *testing.T) {
	const size = int64(37)
	const rangeOffset = int64(9)
	source := newLargeStreamSource(t, size)
	client, err := dav.New(dav.Options{BaseURL: source.URL, User: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)

	want := largeStreamBytes(0, size)
	firstReader, err := io.ReadAll(source.Reader(0))
	if err != nil {
		t.Fatalf("read first independent source reader: %v", err)
	}
	secondReader, err := io.ReadAll(source.Reader(0))
	if err != nil || string(firstReader) != string(want) || string(secondReader) != string(want) {
		t.Fatalf("independent full readers = (%x, %x), err=%v; want %x", firstReader, secondReader, err, want)
	}
	offsetReader, err := io.ReadAll(source.Reader(rangeOffset))
	if err != nil || string(offsetReader) != string(want[rangeOffset:]) {
		t.Fatalf("independent offset reader = %x, err=%v; want %x", offsetReader, err, want[rangeOffset:])
	}
	if invalid, err := io.ReadAll(source.Reader(size + 1)); err != nil || len(invalid) != 0 {
		t.Fatalf("out-of-bounds source reader = %x, err=%v; want empty", invalid, err)
	}

	full, err := client.OpenDownload(context.Background(), "payload.bin", dav.DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if full.StatusCode != http.StatusOK || full.ETag != largeStreamETag ||
		full.ContentLength != size || full.ContentRange != nil {
		closeErr := full.Body.Close()
		t.Fatalf("full response metadata = (%d, %q, %d, %+v), close err=%v",
			full.StatusCode, full.ETag, full.ContentLength, full.ContentRange, closeErr)
	}
	fullBytes, readErr := io.ReadAll(full.Body)
	closeErr := full.Body.Close()
	if readErr != nil || closeErr != nil || string(fullBytes) != string(want) {
		t.Fatalf("full response bytes = %x, read err=%v, close err=%v; want %x", fullBytes, readErr, closeErr, want)
	}

	ranged, err := client.OpenDownload(context.Background(), "payload.bin", dav.DownloadOptions{
		Offset: rangeOffset, ETag: largeStreamETag,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRange := want[rangeOffset:]
	wantContentRange := &dav.ContentRange{Start: rangeOffset, End: size - 1, Total: size}
	if ranged.StatusCode != http.StatusPartialContent || ranged.ETag != largeStreamETag ||
		ranged.ContentLength != int64(len(wantRange)) || ranged.ContentRange == nil ||
		*ranged.ContentRange != *wantContentRange {
		closeErr := ranged.Body.Close()
		t.Fatalf("range response metadata = (%d, %q, %d, %+v), close err=%v",
			ranged.StatusCode, ranged.ETag, ranged.ContentLength, ranged.ContentRange, closeErr)
	}
	rangeBytes, readErr := io.ReadAll(ranged.Body)
	closeErr = ranged.Body.Close()
	if readErr != nil || closeErr != nil || string(rangeBytes) != string(wantRange) {
		t.Fatalf("range response bytes = %x, read err=%v, close err=%v; want %x", rangeBytes, readErr, closeErr, wantRange)
	}

	source.InterruptOnce(3)
	interrupted, err := client.OpenDownload(context.Background(), "payload.bin", dav.DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if interrupted.StatusCode != http.StatusOK || interrupted.ContentLength != size {
		closeErr := interrupted.Body.Close()
		t.Fatalf("interrupted response metadata = (%d, %d), close err=%v",
			interrupted.StatusCode, interrupted.ContentLength, closeErr)
	}
	partial, readErr := io.ReadAll(interrupted.Body)
	closeErr = interrupted.Body.Close()
	if !errors.Is(readErr, io.ErrUnexpectedEOF) || string(partial) != string(want[:3]) || closeErr != nil {
		t.Fatalf("interrupted body = %x, read err=%v, close err=%v; want prefix %x and unexpected EOF",
			partial, readErr, closeErr, want[:3])
	}

	recovered, err := client.OpenDownload(context.Background(), "payload.bin", dav.DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	recoveredBytes, readErr := io.ReadAll(recovered.Body)
	closeErr = recovered.Body.Close()
	if recovered.StatusCode != http.StatusOK || recovered.ContentLength != size ||
		readErr != nil || closeErr != nil || string(recoveredBytes) != string(want) {
		t.Fatalf("response after one-time interruption = status %d, bytes %x, read err=%v, close err=%v",
			recovered.StatusCode, recoveredBytes, readErr, closeErr)
	}

	unsupported, err := client.OpenDownload(context.Background(), "payload.bin", dav.DownloadOptions{
		Offset: size, ETag: largeStreamETag,
	})
	if err != nil {
		t.Fatal(err)
	}
	if unsupported.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		closeErr := unsupported.Body.Close()
		t.Fatalf("out-of-bounds range status = %d, want 416; close err=%v",
			unsupported.StatusCode, closeErr)
	}
	if err := unsupported.Body.Close(); err != nil {
		t.Errorf("close rejected-range response: %v", err)
	}

	rawRequest, err := http.NewRequest(http.MethodGet,
		source.URL+"/remote.php/dav/files/fixture/payload.bin", nil)
	if err != nil {
		t.Fatal(err)
	}
	rawRequest.Header.Set("Range", "bytes=-3")
	rawResponse, err := source.server.Client().Do(rawRequest)
	if err != nil {
		t.Fatal(err)
	}
	if rawResponse.StatusCode != http.StatusRequestedRangeNotSatisfiable ||
		rawResponse.Header.Get("Content-Range") != fmt.Sprintf("bytes */%d", size) ||
		rawResponse.ContentLength != 0 {
		closeErr := rawResponse.Body.Close()
		t.Fatalf("unsupported suffix range response = (%d, %q, %d), close err=%v",
			rawResponse.StatusCode, rawResponse.Header.Get("Content-Range"), rawResponse.ContentLength, closeErr)
	}
	if err := rawResponse.Body.Close(); err != nil {
		t.Errorf("close unsupported-range response: %v", err)
	}

	wantOffsets := []int64{0, rangeOffset, 0, 0, -1, -1}
	gotOffsets := source.Requests()
	if len(gotOffsets) != len(wantOffsets) {
		t.Fatalf("GET offsets = %v, want %v", gotOffsets, wantOffsets)
	}
	for i := range wantOffsets {
		if gotOffsets[i] != wantOffsets[i] {
			t.Fatalf("GET offsets = %v, want %v", gotOffsets, wantOffsets)
		}
	}
	gotOffsets[0] = 12345
	if source.Requests()[0] != 0 {
		t.Fatal("Requests exposed mutable internal request history")
	}
}

func largeStreamBytes(offset, length int64) []byte {
	data := make([]byte, length)
	for i := range data {
		position := uint64(offset + int64(i))
		data[i] = byte(position*29 + position/251 + 0x5a)
	}
	return data
}
