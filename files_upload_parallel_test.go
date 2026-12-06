package gravixlayer

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Large whole-file uploads write disjoint absolute ranges in parallel: the
// first range carries neither offset nor append, every later range carries
// exactly its position, and the ranges partition the payload with no
// overlap — the composition invariant parallel upload relies on.
func TestUploadLargeParallelPositionedRanges(t *testing.T) {
	size := 64*1024*1024 + 8
	payload := make([]byte, size)
	for i := range payload {
		payload[i] = byte((i*7 + 13) % 251)
	}

	var mu sync.Mutex
	type captured struct {
		offset string
		append string
		body   []byte
	}
	var calls []captured
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/upload") {
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
			return
		}
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, captured{offset: r.URL.Query().Get("offset"), append: r.URL.Query().Get("append"), body: body})
		mu.Unlock()
		writeJSON(t, w, 200, []any{map[string]any{"path": "/big.bin", "name": "big.bin", "type": "file"}})
	}))
	defer server.Close()

	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Runtime.Files.Upload(context.Background(), testRuntimeID, "/big.bin", payload, UploadOptions{})
	if err != nil {
		t.Fatal(err)
	}

	rangeBytes := min(64*1024*1024, (size+uploadParallelStreams-1)/uploadParallelStreams)
	ranges := (size + rangeBytes - 1) / rangeBytes
	if len(calls) != ranges {
		t.Fatalf("calls=%d want %d", len(calls), ranges)
	}
	sort.Slice(calls, func(i, j int) bool {
		a, _ := strconv.Atoi(calls[i].offset)
		b, _ := strconv.Atoi(calls[j].offset)
		return a < b
	})
	if calls[0].offset != "" || calls[0].append != "" {
		t.Errorf("first range offset=%q append=%q — want both absent", calls[0].offset, calls[0].append)
	}
	var reassembled []byte
	for index, call := range calls {
		if index > 0 {
			if got := call.offset; got != strconv.Itoa(index*rangeBytes) {
				t.Errorf("range %d offset=%q want %d", index, got, index*rangeBytes)
			}
			if call.append != "" {
				t.Errorf("range %d append=%q — positioned writes never append", index, call.append)
			}
		}
		reassembled = append(reassembled, call.body...)
	}
	if len(reassembled) != size {
		t.Fatalf("reassembled=%d want %d", len(reassembled), size)
	}
	for i := 0; i < size; i += 4096 {
		if reassembled[i] != payload[i] {
			t.Fatalf("byte %d mismatch", i)
		}
	}
	if result.Size != int64(size) {
		t.Errorf("size=%d want %d", result.Size, size)
	}
}

// Appending has no stable position to write at — a large append keeps the
// exact serial chained shape it has always had.
func TestUploadLargeAppendStaysSerial(t *testing.T) {
	size := 64*1024*1024 + 8
	payload := make([]byte, size)
	var mu sync.Mutex
	var appends, offsets []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		appends = append(appends, r.URL.Query().Get("append"))
		offsets = append(offsets, r.URL.Query().Get("offset"))
		mu.Unlock()
		writeJSON(t, w, 200, []any{map[string]any{"path": "/big.bin"}})
	}))
	defer server.Close()

	on := true
	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Runtime.Files.Upload(context.Background(), testRuntimeID, "/big.bin", payload, UploadOptions{Append: &on}); err != nil {
		t.Fatal(err)
	}
	if len(appends) != 2 {
		t.Fatalf("calls=%d want 2", len(appends))
	}
	for i := range appends {
		if appends[i] != "true" {
			t.Errorf("part %d append=%q want true", i, appends[i])
		}
		if offsets[i] != "" {
			t.Errorf("part %d offset=%q — appends never position", i, offsets[i])
		}
	}
}

// Below the parallel threshold an upload stays a single unpositioned
// request — already at the round-trip floor.
func TestUploadBelowParallelThresholdStaysSerial(t *testing.T) {
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		count++
		if got := r.URL.Query().Get("offset"); got != "" {
			t.Errorf("offset=%q on a serial upload", got)
		}
		writeJSON(t, w, 200, []any{map[string]any{"path": "/s.bin"}})
	}))
	defer server.Close()

	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Runtime.Files.Upload(context.Background(), testRuntimeID, "/s.bin", make([]byte, 16*1024*1024-1), UploadOptions{}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("calls=%d want 1", count)
	}
}
