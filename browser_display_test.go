package gravixlayer

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func browserDisplayMock(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			_ = decodeBody(t, r)
		}
		base := "/v1/agents/runtime/" + testRuntimeID
		switch {
		case strings.HasSuffix(path, "/browser/open"):
			writeJSON(t, w, 200, map[string]any{"browser_id": "b", "engine": "chromium", "version": "1", "headless": false, "state": "open"})
		case strings.HasSuffix(path, "/browser") && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"browsers": []any{map[string]any{"browser_id": "b", "engine": "chromium", "state": "open"}}})
		case strings.HasSuffix(path, "/status"):
			writeJSON(t, w, 200, map[string]any{"browser_id": "b", "engine": "chromium", "state": "open", "targets": []any{map[string]any{"target_id": "t", "url": "https://x", "title": "x"}}})
		case strings.HasSuffix(path, "/navigate"):
			writeJSON(t, w, 200, map[string]any{"url": "https://x", "title": "x", "status": 200, "navigated": true, "settled": true})
		case strings.Contains(path, "/actions/"):
			writeJSON(t, w, 200, map[string]any{"ok": true, "navigated": false, "settled": true, "url": "https://x"})
		case strings.HasSuffix(path, "/back") || strings.HasSuffix(path, "/forward") || strings.HasSuffix(path, "/reload") || strings.HasSuffix(path, "/activate"):
			writeJSON(t, w, 200, map[string]any{"target_id": "t", "url": "https://x", "title": "x", "active": true})
		case strings.HasSuffix(path, "/screenshot"):
			writeJSON(t, w, 200, map[string]any{"data": "xx", "format": "png", "width": 1, "height": 1})
		case strings.HasSuffix(path, "/snapshot"):
			writeJSON(t, w, 200, map[string]any{"url": "https://x", "title": "x", "viewport": map[string]any{"width": 100, "height": 100}, "rev": "1", "elements": []any{map[string]any{"ref": "e1", "tag": "button", "role": "button", "rect": map[string]any{"x": 1, "y": 2, "w": 3, "h": 4}}}})
		case strings.HasSuffix(path, "/evaluate"):
			writeJSON(t, w, 200, map[string]any{"value": 1, "error": "", "is_error": false})
		case strings.HasSuffix(path, "/targets") && !strings.Contains(path, "/recording"):
			writeJSON(t, w, 200, map[string]any{"target_id": "t", "targets": []any{map[string]any{"target_id": "t", "url": "https://x"}}})
		case strings.HasSuffix(path, "/downloads") && r.Method == http.MethodPost:
			writeJSON(t, w, 200, map[string]any{"downloads": []any{map[string]any{"id": "d", "filename": "f", "bytes": 1}}})
		case strings.Contains(path, "/downloads/d"):
			writeJSON(t, w, 200, map[string]any{"entry": map[string]any{"id": "d", "filename": "f"}, "data": "eA=="})
		case strings.Contains(path, "/events"):
			if r.Header.Get("Last-Event-ID") != "9" {
				t.Errorf("missing Last-Event-ID")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"seq\":10,\"kind\":\"console\",\"target_id\":\"t\",\"usec\":1,\"detail\":{\"x\":1}}\n\n")
		case strings.HasSuffix(path, "/context"):
			writeJSON(t, w, 200, map[string]any{"context_id": "c", "target_count": 1})
		case strings.HasSuffix(path, "/contexts"):
			writeJSON(t, w, 200, map[string]any{"contexts": []any{map[string]any{"context_id": "c", "target_count": 1}}})
		case strings.Contains(path, "/display/recordings/") && strings.HasSuffix(path, "/video"):
			_, _ = w.Write([]byte("video"))
		case strings.Contains(path, "/display/recordings/") && strings.HasSuffix(path, "/trajectory"):
			_, _ = w.Write([]byte("traj"))
		case strings.Contains(path, "/browser/"):
			writeJSON(t, w, 200, map[string]any{"ok": true, "success": true, "url": "https://view", "browser_url": "https://view", "port": 1})
		case strings.HasPrefix(path, base+"/display") || strings.HasPrefix(path, base+"/desktop"):
			if r.Method == http.MethodDelete {
				writeJSON(t, w, 204, nil)
				return
			}
			writeJSON(t, w, 200, map[string]any{"ok": true, "success": true, "text": "clip", "png_base64": "eA==", "windows": []any{}, "apps": []any{}, "components": []any{}})
		default:
			t.Errorf("unhandled %s %s", r.Method, path)
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	}
}

func TestBrowserPlane(t *testing.T) {
	client, closeServer := testClient(t, browserDisplayMock(t))
	defer closeServer()
	ctx := context.Background()
	b := client.Runtime.Browser
	open, err := b.Open(ctx, testRuntimeID, BrowserOpenOptions{})
	if err != nil || open.BrowserID != "b" {
		t.Fatalf("open=%+v err=%v", open, err)
	}
	if _, err := b.Goto(ctx, testRuntimeID, "https://x", NavigateOptions{}); err != nil {
		t.Fatal(err)
	}
	if list, err := b.List(ctx, testRuntimeID); err != nil || len(list) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if _, err := b.Status(ctx, testRuntimeID, "b"); err != nil {
		t.Fatal(err)
	}
	if nav, err := b.Navigate(ctx, testRuntimeID, "b", "https://x", NavigateOptions{}); err != nil || !nav.Settled {
		t.Fatalf("nav=%+v err=%v", nav, err)
	}
	for name, call := range map[string]func() error{
		"back":     func() error { _, e := b.Back(ctx, testRuntimeID, "b"); return e },
		"forward":  func() error { _, e := b.Forward(ctx, testRuntimeID, "b"); return e },
		"reload":   func() error { _, e := b.Reload(ctx, testRuntimeID, "b"); return e },
		"activate": func() error { _, e := b.Activate(ctx, testRuntimeID, "b", "t"); return e },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if img, err := b.Screenshot(ctx, testRuntimeID, "b", BrowserScreenshotOptions{}); err != nil || img.Format != "png" {
		t.Fatalf("shot=%+v err=%v", img, err)
	}
	if snap, err := b.Snapshot(ctx, testRuntimeID, "b", BrowserSnapshotOptions{}); err != nil || len(snap.Elements) != 1 {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}
	if eval, err := b.Evaluate(ctx, testRuntimeID, "b", "1", EvaluateOptions{}); err != nil || eval.IsError {
		t.Fatalf("eval=%+v err=%v", eval, err)
	}
	target := BrowserRef("e1")
	action := BrowserActionOptions{}
	for name, call := range map[string]func() error{
		"click":          func() error { x, e := b.Click(ctx, testRuntimeID, "b", target, action); return eOrNil(x, e) },
		"dblclick":       func() error { _, e := b.DoubleClick(ctx, testRuntimeID, "b", target, action); return e },
		"hover":          func() error { _, e := b.Hover(ctx, testRuntimeID, "b", target, action); return e },
		"fill":           func() error { _, e := b.Fill(ctx, testRuntimeID, "b", target, "x", action); return e },
		"fillsecret":     func() error { _, e := b.FillSecret(ctx, testRuntimeID, "b", target, "sec", action); return e },
		"type":           func() error { _, e := b.Type(ctx, testRuntimeID, "b", target, "x", action); return e },
		"press":          func() error { _, e := b.Press(ctx, testRuntimeID, "b", "Enter", &target, action); return e },
		"hotkey":         func() error { _, e := b.Hotkey(ctx, testRuntimeID, "b", []string{"Control", "A"}, action); return e },
		"scroll":         func() error { _, e := b.Scroll(ctx, testRuntimeID, "b", &target, 0, 10, action); return e },
		"select":         func() error { _, e := b.Select(ctx, testRuntimeID, "b", target, "x", action); return e },
		"check":          func() error { _, e := b.Check(ctx, testRuntimeID, "b", target, action); return e },
		"uncheck":        func() error { _, e := b.Uncheck(ctx, testRuntimeID, "b", target, action); return e },
		"focus":          func() error { _, e := b.Focus(ctx, testRuntimeID, "b", target, action); return e },
		"blur":           func() error { _, e := b.Blur(ctx, testRuntimeID, "b", target, action); return e },
		"scrollintoview": func() error { _, e := b.ScrollIntoView(ctx, testRuntimeID, "b", target, action); return e },
		"dragto":         func() error { _, e := b.DragTo(ctx, testRuntimeID, "b", target, target, action); return e },
		"upload":         func() error { _, e := b.Upload(ctx, testRuntimeID, "b", target, []string{"/tmp/x"}, action); return e },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := b.Dialog(ctx, testRuntimeID, "b", true, "", false, ""); err != nil {
		t.Fatal(err)
	}
	if x, err := b.Targets(ctx, testRuntimeID, "b", "https://x", true, ""); err != nil || len(x.Targets) != 1 {
		t.Fatalf("targets=%+v err=%v", x, err)
	}
	if x, err := b.Downloads(ctx, testRuntimeID, "b", BrowserDownloadsOptions{}); err != nil || len(x) != 1 {
		t.Fatalf("downloads=%+v err=%v", x, err)
	}
	if x, err := b.Download(ctx, testRuntimeID, "b", "d", BrowserDownloadGetOptions{MetaOnly: true}); err != nil || x.Data != "eA==" {
		t.Fatalf("download=%+v err=%v", x, err)
	}
	if _, err := b.DeleteDownload(ctx, testRuntimeID, "b", "d", true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PDF(ctx, testRuntimeID, "b", "t", BrowserPDFOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.View(ctx, testRuntimeID, "b", nil); err != nil {
		t.Fatal(err)
	}
	if err := b.ViewControl(ctx, testRuntimeID, "b", "shared"); err != nil {
		t.Fatal(err)
	}
	events, err := b.Events(ctx, testRuntimeID, "b", 9, "9", 10)
	if err != nil {
		t.Fatal(err)
	}
	event, err := events.Recv()
	if err != nil || event.Seq != 10 {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	events.Close()
	if x, err := b.ContextCreate(ctx, testRuntimeID, "b", nil); err != nil || x.ContextID != "c" {
		t.Fatalf("context=%+v err=%v", x, err)
	}
	if x, err := b.Contexts(ctx, testRuntimeID, "b"); err != nil || len(x) != 1 {
		t.Fatalf("contexts=%+v err=%v", x, err)
	}
	if err := b.ContextDelete(ctx, testRuntimeID, "b", "c"); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"storageExport":   func() error { _, e := b.StorageExport(ctx, testRuntimeID, "b", ""); return e },
		"storageImport":   func() error { return b.StorageImport(ctx, testRuntimeID, "b", map[string]any{}, "") },
		"emulate":         func() error { _, e := b.Emulate(ctx, testRuntimeID, "b", nil); return e },
		"intercept":       func() error { _, e := b.Intercept(ctx, testRuntimeID, "b", nil, ""); return e },
		"interceptClear":  func() error { _, e := b.InterceptClear(ctx, testRuntimeID, "b", nil, ""); return e },
		"auth":            func() error { _, e := b.Auth(ctx, testRuntimeID, "b", nil); return e },
		"extensionLoad":   func() error { _, e := b.ExtensionLoad(ctx, testRuntimeID, "b", "/x"); return e },
		"extensionUnload": func() error { _, e := b.ExtensionUnload(ctx, testRuntimeID, "b", "x"); return e },
		"cdp":             func() error { _, e := b.CDPEndpoint(ctx, testRuntimeID, "b", 0, ""); return e },
		"cdpstop":         func() error { return b.CDPEndpointStop(ctx, testRuntimeID, "b") },
		"bidi":            func() error { _, e := b.BiDiEndpoint(ctx, testRuntimeID, "b", 0, ""); return e },
		"bidistop":        func() error { return b.BiDiEndpointStop(ctx, testRuntimeID, "b") },
		"waitcontrol":     func() error { _, e := b.WaitControl(ctx, testRuntimeID, "b", "agent", 0); return e },
		"captchasolve":    func() error { _, e := b.CaptchaSolve(ctx, testRuntimeID, "b", "tok", ""); return e },
		"actionstatus":    func() error { _, e := b.ActionStatus(ctx, testRuntimeID, "b", "k", 0); return e },
		"fillform": func() error {
			_, e := b.FillForm(ctx, testRuntimeID, "b", []BrowserFieldFill{{Target: BrowserRef("e1"), Text: "x"}}, BrowserActionOptions{})
			return e
		},
		"approval":        func() error { _, e := b.ApprovalRequest(ctx, testRuntimeID, "b", nil); return e },
		"approvalresolve": func() error { _, e := b.ApprovalResolve(ctx, testRuntimeID, "b", "x", true); return e },
		"content":         func() error { _, e := b.Content(ctx, testRuntimeID, "b", "t"); return e },
		"cookies":         func() error { _, e := b.Cookies(ctx, testRuntimeID, "b", map[string]any{"op": "list"}); return e },
		"recstart":        func() error { _, e := b.RecordingStart(ctx, testRuntimeID, "b", "t", BrowserRecordingOptions{}); return e },
		"recstop":         func() error { _, e := b.RecordingStop(ctx, testRuntimeID, "b", "t"); return e },
		"recexport":       func() error { _, e := b.RecordingExport(ctx, testRuntimeID, "b", nil); return e },
		"profileexport":   func() error { _, e := b.ProfileExport(ctx, testRuntimeID, "b", nil); return e },
		"profileimport":   func() error { _, e := b.ProfileImport(ctx, testRuntimeID, "b", nil); return e },
		"replay":          func() error { _, e := b.Replay(ctx, testRuntimeID, "b", nil); return e },
		"fork":            func() error { _, e := b.Fork(ctx, testRuntimeID, "b", nil); return e },
		"raw": func() error {
			var x map[string]any
			return b.Raw(ctx, http.MethodPost, testRuntimeID, "b", "/content", nil, &x)
		},
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := b.Close(ctx, testRuntimeID, "b"); err != nil {
		t.Fatal(err)
	}
}
func eOrNil(_ *BrowserActionResult, err error) error { return err }

func TestDisplayAndDesktop(t *testing.T) {
	client, closeServer := testClient(t, browserDisplayMock(t))
	defer closeServer()
	ctx := context.Background()
	d := client.Runtime.Display
	for name, call := range map[string]func() error{
		"enable":       func() error { _, e := d.Enable(ctx, testRuntimeID, nil); return e },
		"disable":      func() error { return d.Disable(ctx, testRuntimeID) },
		"status":       func() error { _, e := d.Status(ctx, testRuntimeID); return e },
		"info":         func() error { _, e := d.Info(ctx, testRuntimeID); return e },
		"position":     func() error { _, e := d.Position(ctx, testRuntimeID); return e },
		"keys":         func() error { _, e := d.Keys(ctx, testRuntimeID); return e },
		"screenshot":   func() error { _, e := d.Screenshot(ctx, testRuntimeID, nil); return e },
		"click":        func() error { return d.Click(ctx, testRuntimeID, 1, 2, "") },
		"down":         func() error { return d.MouseDown(ctx, testRuntimeID, 1, 2, "") },
		"up":           func() error { return d.MouseUp(ctx, testRuntimeID, 1, 2, "") },
		"drag":         func() error { return d.Drag(ctx, testRuntimeID, 1, 2, 3, 4, "") },
		"move":         func() error { return d.Move(ctx, testRuntimeID, 1, 2) },
		"scroll":       func() error { return d.Scroll(ctx, testRuntimeID, 1, 2) },
		"type":         func() error { return d.Type(ctx, testRuntimeID, "x", nil) },
		"press":        func() error { return d.Press(ctx, testRuntimeID, "Enter") },
		"hotkey":       func() error { return d.Hotkey(ctx, testRuntimeID, []string{"Control", "A"}) },
		"setclip":      func() error { return d.SetClipboard(ctx, testRuntimeID, "x") },
		"wait":         func() error { _, e := d.WaitStable(ctx, testRuntimeID, 0, 0); return e },
		"view":         func() error { _, e := d.View(ctx, testRuntimeID, nil); return e },
		"stopview":     func() error { return d.StopView(ctx, testRuntimeID) },
		"act":          func() error { _, e := d.Act(ctx, testRuntimeID, []map[string]any{{"type": "click"}}, nil); return e },
		"resize":       func() error { _, e := d.Resize(ctx, testRuntimeID, 1024, 768, 0); return e },
		"windows":      func() error { _, e := d.Windows(ctx, testRuntimeID, ""); return e },
		"windowop":     func() error { _, e := d.WindowOp(ctx, testRuntimeID, 1, "focus", nil); return e },
		"apps":         func() error { _, e := d.Apps(ctx, testRuntimeID); return e },
		"launch":       func() error { _, e := d.LaunchApp(ctx, testRuntimeID, "x", nil); return e },
		"open":         func() error { _, e := d.Open(ctx, testRuntimeID, "x", nil); return e },
		"setclipimg":   func() error { return d.SetClipboardImage(ctx, testRuntimeID, "eA==") },
		"a11ysnap":     func() error { _, e := d.A11ySnapshot(ctx, testRuntimeID, nil); return e },
		"a11yfind":     func() error { _, e := d.A11yFind(ctx, testRuntimeID, nil); return e },
		"a11yaction":   func() error { _, e := d.A11yAction(ctx, testRuntimeID, "click", "r", nil); return e },
		"recordstart":  func() error { _, e := d.RecordStart(ctx, testRuntimeID, nil); return e },
		"recordings":   func() error { _, e := d.Recordings(ctx, testRuntimeID); return e },
		"recording":    func() error { _, e := d.Recording(ctx, testRuntimeID, "r"); return e },
		"recordstop":   func() error { _, e := d.RecordStop(ctx, testRuntimeID, "r"); return e },
		"recordmark":   func() error { _, e := d.RecordMark(ctx, testRuntimeID, "r", "x"); return e },
		"viewcontrol":  func() error { return d.ViewControl(ctx, testRuntimeID, "shared") },
		"recorddelete": func() error { return d.RecordDelete(ctx, testRuntimeID, "r") },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if text, err := d.GetClipboard(ctx, testRuntimeID); err != nil || text != "clip" {
		t.Fatalf("clip=%q err=%v", text, err)
	}
	if img, err := d.GetClipboardImage(ctx, testRuntimeID); err != nil || img != "eA==" {
		t.Fatalf("clipimg=%q err=%v", img, err)
	}
	if video, err := d.RecordVideo(ctx, testRuntimeID, "r"); err != nil || string(video) != "video" {
		t.Fatalf("video=%q err=%v", video, err)
	}
	if traj, err := d.RecordTrajectory(ctx, testRuntimeID, "r"); err != nil || string(traj) != "traj" {
		t.Fatalf("traj=%q err=%v", traj, err)
	}
	desk := client.Runtime.Desktop
	if _, err := desk.Components(ctx, testRuntimeID); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.StartComponent(ctx, testRuntimeID, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.StopComponent(ctx, testRuntimeID, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.RestartComponent(ctx, testRuntimeID, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.Logs(ctx, testRuntimeID, "x", 10); err != nil {
		t.Fatal(err)
	}
}
