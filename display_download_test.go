package gravixlayer

// Streaming artifact download tests. Artifacts run to multiple gigabytes at
// the encoder's bitrate ceiling over the recording duration cap — the
// download path streams to disk in constant memory, and a failed stream
// never leaves a partial artifact behind.

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func downloadTestClient(t *testing.T, handler http.HandlerFunc) (*Client, func()) {
	t.Helper()
	srv := httptest.NewServer(handler)
	c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
	if err != nil {
		srv.Close()
		t.Fatal(err)
	}
	return c, srv.Close
}

func TestDownloadRecordVideoExactBytesAcrossChunks(t *testing.T) {
	// 3 MiB+ of patterned bytes — large enough that the body crosses many
	// transport frames, exercising the copy loop end to end.
	payload := make([]byte, 3*1024*1024+7)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	c, closeSrv := downloadTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/display/recordings/r1/video") {
			t.Errorf("wrong path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(payload)
	})
	defer closeSrv()

	out := filepath.Join(t.TempDir(), "video.mp4")
	if err := c.Runtime.Display.DownloadRecordVideo(context.Background(), testRuntimeID, "r1", out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("bytes differ: got %d want %d", len(got), len(payload))
	}
}

func TestDownloadArchiveCreatesParentDirectories(t *testing.T) {
	c, closeSrv := downloadTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/agents/recordings/arch-9/trajectory") {
			t.Errorf("wrong path: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte("{}\n"))
	})
	defer closeSrv()

	out := filepath.Join(t.TempDir(), "deep", "nested", "dir", "traj.jsonl")
	if err := c.Runtime.Display.DownloadArchiveTrajectory(context.Background(), "arch-9", out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "{}\n" {
		t.Fatalf("got %q", got)
	}
}

func TestDownloadErrorStatusLeavesNoFile(t *testing.T) {
	c, closeSrv := downloadTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"archive not found"}`))
	})
	defer closeSrv()

	dir := t.TempDir()
	out := filepath.Join(dir, "video.mp4")
	if err := c.Runtime.Display.DownloadArchiveVideo(context.Background(), "gone", out); err == nil {
		t.Fatal("a 404 download must error")
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("no file must exist after an error status, stat err=%v", statErr)
	}
}

func TestDownloadTruncatedStreamRemovesPartial(t *testing.T) {
	// A raw TCP server that promises 1 MiB, delivers a fraction, then
	// closes: the honest truncated-download shape. The client must error
	// and remove the partial — never leave it behind.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 4096)
		_, _ = conn.Read(buf) // consume the request head
		promised := 1024 * 1024
		fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", promised)
		_, _ = conn.Write(bytes.Repeat([]byte{7}, 4096))
		// close with the body short
	}()

	c, err := NewClient(WithBaseURL("http://"+listener.Addr().String()), WithAPIKey("k"), WithRequestZeroRetry())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "video.mp4")
	err = c.Runtime.Display.DownloadRecordVideo(context.Background(), testRuntimeID, "r1", out)
	if err == nil {
		t.Fatal("a short body must error, not complete")
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("the partial file must be removed, stat err=%v", statErr)
	}
}

func TestDownloadRecordingRoutesResolveRuntimeScopedPaths(t *testing.T) {
	var seen []string
	c, closeSrv := downloadTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte("x"))
	})
	defer closeSrv()

	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "a")
	if err := c.Runtime.Display.DownloadRecordVideo(ctx, testRuntimeID, "r1", out); err != nil {
		t.Fatal(err)
	}
	if err := c.Runtime.Display.DownloadRecordTrajectory(ctx, testRuntimeID, "r1", out); err != nil {
		t.Fatal(err)
	}
	if err := c.Runtime.Display.DownloadArchiveVideo(ctx, "arch-1", out); err != nil {
		t.Fatal(err)
	}
	if err := c.Runtime.Display.DownloadArchiveTrajectory(ctx, "arch-1", out); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /v1/agents/runtime/" + testRuntimeID + "/display/recordings/r1/video",
		"GET /v1/agents/runtime/" + testRuntimeID + "/display/recordings/r1/trajectory",
		"GET /v1/agents/recordings/arch-1/video",
		"GET /v1/agents/recordings/arch-1/trajectory",
	}
	if len(seen) != len(want) {
		t.Fatalf("seen %v", seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("call %d: got %q want %q", i, seen[i], want[i])
		}
	}
}
