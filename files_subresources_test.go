package gravixlayer

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func filesMock(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		body := map[string]any{}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			body = decodeBody(t, r)
		} else {
			_, _ = io.Copy(io.Discard, r.Body)
		}
		switch {
		case strings.HasSuffix(path, "/files/read"):
			writeJSON(t, w, 200, map[string]any{"content": "abc", "path": body["path"], "size": 3})
		case strings.HasSuffix(path, "/files/write"):
			writeJSON(t, w, 200, map[string]any{"message": "written", "path": body["path"], "bytes_written": 3})
		case strings.HasSuffix(path, "/files/delete"):
			writeJSON(t, w, 200, map[string]any{"message": "deleted", "path": body["path"]})
		case strings.HasSuffix(path, "/files/list"):
			writeJSON(t, w, 200, map[string]any{"files": []any{map[string]any{"name": "a", "size": 1, "is_dir": false}}})
		case strings.HasSuffix(path, "/files?") || strings.Contains(path, "/files?") || strings.HasSuffix(path, "/files"):
			writeJSON(t, w, 200, map[string]any{"files": []any{map[string]any{"path": r.URL.Query().Get("path"), "name": "x", "type": "file", "size": 3}}})
		case strings.HasSuffix(path, "/files/create-directory"):
			writeJSON(t, w, 200, map[string]any{"message": "created", "success": true})
		case strings.HasSuffix(path, "/files/info"):
			writeJSON(t, w, 200, map[string]any{"exists": true, "info": map[string]any{"name": "a", "size": 1}})
		case strings.HasSuffix(path, "/files/set-mode"):
			writeJSON(t, w, 200, map[string]any{"message": "ok", "success": true})
		case strings.HasSuffix(path, "/files/move"):
			writeJSON(t, w, 200, map[string]any{"success": true, "source": body["source"], "destination": body["destination"]})
		case strings.HasSuffix(path, "/files/copy"):
			writeJSON(t, w, 200, map[string]any{"success": true, "source": body["source"], "destination": body["destination"]})
		case strings.HasSuffix(path, "/files/chown"):
			writeJSON(t, w, 200, map[string]any{"success": true, "path": body["path"], "message": "ok"})
		case strings.HasSuffix(path, "/files/find"):
			writeJSON(t, w, 200, map[string]any{"success": true, "matches": []any{map[string]any{"path": "/a", "line": 1, "column": 1, "content": "x"}}, "files_scanned": 1})
		case strings.HasSuffix(path, "/files/replace"):
			writeJSON(t, w, 200, map[string]any{"success": true, "files": []any{map[string]any{"path": "/a", "replacements": 1}}, "total_replacements": 1, "files_scanned": 1})
		case strings.HasSuffix(path, "/files/watch"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"create\",\"name\":\"a\",\"path\":\"/workspace/a\"}\n\n")
		case strings.HasSuffix(path, "/upload"):
			writeJSON(t, w, 200, map[string]any{"message": "uploaded", "path": "/workspace/x", "size": 3})
		case strings.HasSuffix(path, "/download"):
			w.WriteHeader(200)
			_, _ = w.Write([]byte("abc"))
		case strings.HasSuffix(path, "/pty") && r.Method == http.MethodPost:
			if body["shell"] != nil || body["cols"] != nil {
				t.Errorf("pty body=%v", body)
			}
			writeJSON(t, w, 200, map[string]any{"session_id": "s", "runtime_id": testRuntimeID, "pid": 1, "shell": "/bin/bash", "cols": 80, "rows": 24, "status": "running"})
		case strings.HasSuffix(path, "/pty") && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"sessions": []any{map[string]any{"session_id": "s", "runtime_id": testRuntimeID}}})
		case strings.HasSuffix(path, "/pty/s") && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"session_id": "s", "runtime_id": testRuntimeID, "status": "running"})
		case strings.HasSuffix(path, "/pty/s/input"):
			if body["data"] != "x" && body["data_base64"] != base64.StdEncoding.EncodeToString([]byte("x")) {
				t.Errorf("input=%v", body)
			}
			writeJSON(t, w, 200, map[string]any{"success": true, "bytes_written": 1})
		case strings.HasSuffix(path, "/pty/s/resize") || strings.HasSuffix(path, "/pty/s/signal"):
			writeJSON(t, w, 200, map[string]any{"success": true})
		case strings.HasSuffix(path, "/pty/s/stream"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprintf(w, "data: {\"type\":\"data\",\"data\":%q}\n\ndata: {\"type\":\"exit\",\"exit_code\":0,\"status\":\"exited\"}\n\n", base64.StdEncoding.EncodeToString([]byte("out")))
		case strings.HasSuffix(path, "/pty/s") && r.Method == http.MethodDelete:
			writeJSON(t, w, 200, map[string]any{"success": true})
		case strings.Contains(path, "/git/"):
			writeJSON(t, w, 200, map[string]any{"success": true, "exit_code": 0, "stdout": "ok"})
		case strings.HasSuffix(path, "/services") && r.Method == http.MethodPost:
			writeJSON(t, w, 200, map[string]any{"runtime_id": testRuntimeID, "port": 8000, "url": "https://svc", "service_url": "https://svc", "token": "tok"})
		case strings.HasSuffix(path, "/services") && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"services": []any{map[string]any{"runtime_id": testRuntimeID, "port": 8000, "url": "https://svc"}}})
		case strings.HasSuffix(path, "/services/8000"):
			writeJSON(t, w, 204, nil)
		default:
			t.Errorf("unhandled %s %s", r.Method, path)
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	}
}

func TestFilesPTYGitAndServices(t *testing.T) {
	client, closeServer := testClient(t, filesMock(t))
	defer closeServer()
	ctx := context.Background()
	f := client.Runtime.Files
	if got, err := f.Read(ctx, testRuntimeID, "/workspace/a", 0, 0); err != nil || got.Content != "abc" {
		t.Fatalf("read=%+v err=%v", got, err)
	}
	if _, err := f.Write(ctx, testRuntimeID, "/workspace/a", "abc", WriteFileOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Delete(ctx, testRuntimeID, "/workspace/a", false); err != nil {
		t.Fatal(err)
	}
	if list, err := f.List(ctx, testRuntimeID, "/workspace"); err != nil || len(list.Files) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if up, err := f.Upload(ctx, testRuntimeID, "/workspace/x", []byte("abc"), UploadOptions{Mode: FormatFileMode(0o644)}); err != nil || up.Size != 3 {
		t.Fatalf("upload=%+v err=%v", up, err)
	}
	if many, err := f.WriteMany(ctx, testRuntimeID, []WriteEntry{{Path: "/workspace/x", Data: []byte("abc")}, {Path: "/workspace/y", Data: []byte("abc")}}, WriteManyOptions{Concurrency: 2}); err != nil || len(many.Files) != 2 || many.PartialFailure {
		t.Fatalf("many=%+v err=%v", many, err)
	}
	if _, err := f.CreateDirectory(ctx, testRuntimeID, "/workspace/d", true, "0755"); err != nil {
		t.Fatal(err)
	}
	if info, err := f.GetInfo(ctx, testRuntimeID, "/workspace/a"); err != nil || !info.Exists {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if _, err := f.SetPermissions(ctx, testRuntimeID, "/workspace/a", "0644"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Move(ctx, testRuntimeID, "/workspace/a", "/workspace/b", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Copy(ctx, testRuntimeID, "/workspace/b", "/workspace/a", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Chown(ctx, testRuntimeID, "/workspace/a", "root", "", false); err != nil {
		t.Fatal(err)
	}
	if found, err := f.Find(ctx, testRuntimeID, "/workspace", FindOptions{Pattern: "x"}); err != nil || len(found.Matches) != 1 {
		t.Fatalf("find=%+v err=%v", found, err)
	}
	if replaced, err := f.Replace(ctx, testRuntimeID, "/workspace", "x", "y", ReplaceOptions{}); err != nil || replaced.TotalReplacements != 1 {
		t.Fatalf("replace=%+v err=%v", replaced, err)
	}
	watch, err := f.Watch(ctx, testRuntimeID, "/workspace", false)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := watch.Recv()
	if err != nil || ev.Type != "create" {
		t.Fatalf("watch=%+v err=%v", ev, err)
	}
	watch.Close()
	if up, err := f.UploadFile(ctx, testRuntimeID, []byte("abc"), "/workspace/x"); err != nil || up.Size != 3 {
		t.Fatalf("uploadFile=%+v err=%v", up, err)
	}
	if data, err := f.Download(ctx, testRuntimeID, "/workspace/x", 0, 3); err != nil || string(data) != "abc" {
		t.Fatalf("download=%q err=%v", data, err)
	}
	if text, err := f.DownloadText(ctx, testRuntimeID, "/workspace/x", 0, 3); err != nil || text != "abc" {
		t.Fatalf("text=%q err=%v", text, err)
	}

	p := client.Runtime.PTY
	if sess, err := p.Create(ctx, testRuntimeID, CreatePtyOptions{}); err != nil || sess.SessionID != "s" {
		t.Fatalf("pty=%+v err=%v", sess, err)
	}
	if sessions, err := p.List(ctx, testRuntimeID); err != nil || len(sessions) != 1 {
		t.Fatalf("sessions=%+v err=%v", sessions, err)
	}
	if _, err := p.Get(ctx, testRuntimeID, "s"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SendText(ctx, testRuntimeID, "s", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SendInput(ctx, testRuntimeID, "s", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if ok, err := p.Resize(ctx, testRuntimeID, "s", 80, 24); err != nil || !ok {
		t.Fatalf("resize=%v err=%v", ok, err)
	}
	if ok, err := p.Signal(ctx, testRuntimeID, "s", "TERM"); err != nil || !ok {
		t.Fatalf("signal=%v err=%v", ok, err)
	}
	ps, err := p.Stream(ctx, testRuntimeID, "s")
	if err != nil {
		t.Fatal(err)
	}
	pe, err := ps.Recv()
	if err != nil || string(pe.Data) != "out" {
		t.Fatalf("pty event=%+v err=%v", pe, err)
	}
	ps.Close()
	if ok, err := p.Kill(ctx, testRuntimeID, "s"); err != nil || !ok {
		t.Fatalf("pty kill=%v err=%v", ok, err)
	}

	g := client.Runtime.Git
	for name, call := range map[string]func() error{
		"clone": func() error {
			_, e := g.Clone(ctx, testRuntimeID, "https://example.com/r.git", "/workspace/r", GitCloneOptions{})
			return e
		},
		"status":        func() error { _, e := g.Status(ctx, testRuntimeID, "/workspace/r"); return e },
		"branch-list":   func() error { _, e := g.BranchList(ctx, testRuntimeID, "/workspace/r", "all"); return e },
		"checkout":      func() error { _, e := g.Checkout(ctx, testRuntimeID, "/workspace/r", "main"); return e },
		"pull":          func() error { _, e := g.Pull(ctx, testRuntimeID, "/workspace/r", GitFetchOptions{}); return e },
		"fetch":         func() error { _, e := g.Fetch(ctx, testRuntimeID, "/workspace/r", GitFetchOptions{}); return e },
		"push":          func() error { _, e := g.Push(ctx, testRuntimeID, "/workspace/r", GitPushOptions{}); return e },
		"add":           func() error { _, e := g.Add(ctx, testRuntimeID, "/workspace/r", nil); return e },
		"commit":        func() error { _, e := g.Commit(ctx, testRuntimeID, "/workspace/r", "m", GitCommitOptions{}); return e },
		"create-branch": func() error { _, e := g.CreateBranch(ctx, testRuntimeID, "/workspace/r", "b", ""); return e },
		"delete-branch": func() error { _, e := g.DeleteBranch(ctx, testRuntimeID, "/workspace/r", "b", true); return e },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	svc, err := client.Runtime.Services.Publish(ctx, testRuntimeID, 8000, PublishOptions{})
	if err != nil || svc.Token != "tok" {
		t.Fatalf("service=%+v err=%v", svc, err)
	}
	if services, err := client.Runtime.Services.List(ctx, testRuntimeID); err != nil || len(services) != 1 {
		t.Fatalf("services=%+v err=%v", services, err)
	}
	if err := client.Runtime.Services.Revoke(ctx, testRuntimeID, 8000); err != nil {
		t.Fatal(err)
	}
}
