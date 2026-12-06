package gravixlayer

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Large whole-file downloads fetch exact disjoint ranges in parallel: the
// probe pins the first chunk, one stat fixes the size, and every later read
// is an exact absolute range — concurrent readers can never overlap or
// interfere because the ranges partition the file.
func TestDownloadLargeParallelExactRanges(t *testing.T) {
	size := int64(64*1024*1024 + 12345)
	// Byte pattern deterministic per absolute position so reassembly is verifiable.
	byteAt := func(i int64) byte { return byte((i*7 + 13) % 251) }

	var mu sync.Mutex
	var ranges [][2]int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/download"):
			q := r.URL.Query()
			off, _ := strconv.ParseInt(q.Get("offset"), 10, 64)
			n, _ := strconv.ParseInt(q.Get("length"), 10, 64)
			if n == 0 {
				n = size - off
			}
			if off+n > size {
				n = size - off
			}
			mu.Lock()
			ranges = append(ranges, [2]int64{off, n})
			mu.Unlock()
			w.Header().Set("Content-Type", "application/octet-stream")
			buf := make([]byte, n)
			for i := int64(0); i < n; i++ {
				buf[i] = byteAt(off + i)
			}
			w.WriteHeader(200)
			_, _ = w.Write(buf)
		case strings.HasSuffix(r.URL.Path, "/files/info"):
			writeJSON(t, w, 200, map[string]any{
				"exists": true,
				"info":   map[string]any{"name": "big.bin", "size": size, "is_dir": false, "modified_at": "2026-12-06T00:00:00Z"},
			})
		default:
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	}))
	defer server.Close()

	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Runtime.Files.Download(context.Background(), testRuntimeID, "/big.bin", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(got)) != size {
		t.Fatalf("len=%d want %d", len(got), size)
	}
	for _, probe := range []int64{0, size / 2, size - 1} {
		if got[probe] != byteAt(probe) {
			t.Fatalf("byte at %d wrong: got %d want %d", probe, got[probe], byteAt(probe))
		}
	}
	// Every request — probe plus parallel tail — is exact, disjoint, and
	// together they tessellate the file precisely once.
	mu.Lock()
	defer mu.Unlock()
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	if len(ranges) < 2 {
		t.Fatalf("parallel ranges=%d — want the tail split across readers", len(ranges))
	}
	at := int64(0)
	for _, rg := range ranges {
		if rg[0] != at {
			t.Fatalf("range starts at %d, want %d — ranges must tessellate exactly", rg[0], at)
		}
		at += rg[1]
	}
	if at != size {
		t.Fatalf("ranges end at %d, want file size %d", at, size)
	}
}

// A small file ends inside the probe: exactly one round trip, no stat, no
// follow-up reads — the serial cost small files always paid.
func TestDownloadSmallSingleRoundTrip(t *testing.T) {
	payload := []byte("small file body")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.HasSuffix(r.URL.Path, "/files/info") {
			t.Error("stat must not fire for a short probe")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(200)
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Runtime.Files.Download(context.Background(), testRuntimeID, "/s.txt", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("got %q want %q", got, payload)
	}
	if calls != 1 {
		t.Fatalf("calls=%d want exactly 1", calls)
	}
}

// An explicit length is a single bounded read, unchanged by the parallel
// whole-file machinery.
func TestDownloadExplicitLengthPassthrough(t *testing.T) {
	var seenOffset, seenLength string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenOffset = r.URL.Query().Get("offset")
		seenLength = r.URL.Query().Get("length")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer server.Close()

	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Runtime.Files.Download(context.Background(), testRuntimeID, "/f", 100, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 {
		t.Fatalf("len=%d want 10", len(got))
	}
	if seenOffset != "100" || seenLength != "10" {
		t.Fatalf("offset=%q length=%q want 100/10", seenOffset, seenLength)
	}
}

// When the stat contradicts the probe — size 0 as virtual filesystems report
// for files that yield content — the reader falls back to serial paging
// until a short read ends the file.
func TestDownloadSizelessSerialPaging(t *testing.T) {
	size := int64(64*1024*1024 + 777)
	byteAt := func(i int64) byte { return byte((i*3 + 5) % 249) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/download"):
			q := r.URL.Query()
			off, _ := strconv.ParseInt(q.Get("offset"), 10, 64)
			n, _ := strconv.ParseInt(q.Get("length"), 10, 64)
			if off+n > size {
				n = size - off
			}
			if n < 0 {
				n = 0
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			buf := make([]byte, n)
			for i := int64(0); i < n; i++ {
				buf[i] = byteAt(off + i)
			}
			w.WriteHeader(200)
			_, _ = w.Write(buf)
		case strings.HasSuffix(r.URL.Path, "/files/info"):
			writeJSON(t, w, 200, map[string]any{"exists": true, "info": map[string]any{"name": "v", "size": 0, "is_dir": false, "modified_at": "2026-12-06T00:00:00Z"}})
		default:
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	}))
	defer server.Close()

	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Runtime.Files.Download(context.Background(), testRuntimeID, "/v", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(got)) != size {
		t.Fatalf("len=%d want %d", len(got), size)
	}
	if got[size-1] != byteAt(size-1) {
		t.Fatal("tail byte wrong — serial paging misassembled")
	}
}

// A failed probe surfaces the error rather than paging past it.
func TestDownloadProbeErrorSurfaces(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 500, map[string]any{"message": "boom"})
	}))
	defer server.Close()

	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Runtime.Files.Download(context.Background(), testRuntimeID, "/f", 0, 0)
	if err == nil {
		t.Fatal("want error")
	}
	if got := fmt.Sprint(err); !strings.Contains(got, "boom") && !strings.Contains(got, "500") {
		t.Fatalf("error %q does not carry the server failure", got)
	}
}
