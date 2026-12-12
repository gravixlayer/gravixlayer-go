package gravixlayer

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

type RuntimeDisplayService struct{ client *Client }

func (s *RuntimeDisplayService) call(ctx context.Context, runtimeID, suffix string, body map[string]any, out any, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/display"+suffix, jsonBody{body}, out, options...)
}
func (s *RuntimeDisplayService) get(ctx context.Context, runtimeID, suffix string, out any, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/display"+suffix, nil, out, options...)
}
func (s *RuntimeDisplayService) delete(ctx context.Context, runtimeID, suffix string, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodDelete, agentsService, "runtime/"+runtimeID+"/display"+suffix, nil, nil, options...)
}
func (s *RuntimeDisplayService) Enable(ctx context.Context, runtimeID string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/enable", params, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Disable(ctx context.Context, runtimeID string, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/disable", nil, nil, options...)
}
func (s *RuntimeDisplayService) Status(ctx context.Context, runtimeID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.get(ctx, runtimeID, "/status", &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Info(ctx context.Context, runtimeID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.get(ctx, runtimeID, "/info", &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Position(ctx context.Context, runtimeID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.get(ctx, runtimeID, "/position", &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Keys(ctx context.Context, runtimeID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.get(ctx, runtimeID, "/keys", &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Screenshot(ctx context.Context, runtimeID string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/screenshot", params, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Click(ctx context.Context, runtimeID string, x, y int, button string, options ...CallOption) error {
	if button == "" {
		button = "left"
	}
	return s.call(ctx, runtimeID, "/mouse/click", map[string]any{"x": x, "y": y, "button": button}, nil, options...)
}
func (s *RuntimeDisplayService) MouseDown(ctx context.Context, runtimeID string, x, y int, button string, options ...CallOption) error {
	if button == "" {
		button = "left"
	}
	return s.call(ctx, runtimeID, "/mouse/down", map[string]any{"x": x, "y": y, "button": button}, nil, options...)
}
func (s *RuntimeDisplayService) MouseUp(ctx context.Context, runtimeID string, x, y int, button string, options ...CallOption) error {
	if button == "" {
		button = "left"
	}
	return s.call(ctx, runtimeID, "/mouse/up", map[string]any{"x": x, "y": y, "button": button}, nil, options...)
}
func (s *RuntimeDisplayService) Drag(ctx context.Context, runtimeID string, x1, y1, x2, y2 int, button string, options ...CallOption) error {
	if button == "" {
		button = "left"
	}
	return s.call(ctx, runtimeID, "/mouse/drag", map[string]any{"x": x1, "y": y1, "to_x": x2, "to_y": y2, "button": button}, nil, options...)
}
func (s *RuntimeDisplayService) Move(ctx context.Context, runtimeID string, x, y int, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/mouse/move", map[string]any{"x": x, "y": y}, nil, options...)
}
func (s *RuntimeDisplayService) Scroll(ctx context.Context, runtimeID string, dx, dy int, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/mouse/scroll", map[string]any{"dx": dx, "dy": dy}, nil, options...)
}

// Type types text at the current focus. A secret may be typed instead by
// passing an empty text and params["secret_ref"] — the secret resolves
// server-side against the runtime's attached secrets and the value never
// crosses the client or appears in any recording.
func (s *RuntimeDisplayService) Type(ctx context.Context, runtimeID, text string, params map[string]any, options ...CallOption) error {
	body := map[string]any{"text": text}
	for k, v := range params {
		body[k] = v
	}
	return s.call(ctx, runtimeID, "/keyboard/type", body, nil, options...)
}
func (s *RuntimeDisplayService) Press(ctx context.Context, runtimeID, key string, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/keyboard/press", map[string]any{"key": key}, nil, options...)
}
func (s *RuntimeDisplayService) Hotkey(ctx context.Context, runtimeID string, keys []string, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/keyboard/hotkey", map[string]any{"keys": keys}, nil, options...)
}
func (s *RuntimeDisplayService) GetClipboard(ctx context.Context, runtimeID string, options ...CallOption) (string, error) {
	var out struct {
		Text string `json:"text"`
	}
	err := s.call(ctx, runtimeID, "/clipboard", map[string]any{"op": "get"}, &out, options...)
	return out.Text, err
}
func (s *RuntimeDisplayService) SetClipboard(ctx context.Context, runtimeID, text string, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/clipboard", map[string]any{"op": "set", "text": text}, nil, options...)
}
func (s *RuntimeDisplayService) WaitStable(ctx context.Context, runtimeID string, stableMS, timeoutMS int, options ...CallOption) (map[string]any, error) {
	if stableMS == 0 {
		stableMS = 300
	}
	if timeoutMS == 0 {
		timeoutMS = 10000
	}
	var out map[string]any
	err := s.call(ctx, runtimeID, "/wait_stable", map[string]any{"stable_ms": stableMS, "timeout_ms": timeoutMS}, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) View(ctx context.Context, runtimeID string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/view", params, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) StopView(ctx context.Context, runtimeID string, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/view/stop", nil, nil, options...)
}
func (s *RuntimeDisplayService) Act(ctx context.Context, runtimeID string, actions []map[string]any, params map[string]any, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"actions": actions}
	for k, v := range params {
		body[k] = v
	}
	var out map[string]any
	err := s.call(ctx, runtimeID, "/act", body, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Resize(ctx context.Context, runtimeID string, width, height, dpi int, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"width": width, "height": height}
	if dpi > 0 {
		body["dpi"] = dpi
	}
	var out map[string]any
	err := s.call(ctx, runtimeID, "/resize", body, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Windows(ctx context.Context, runtimeID, windowClass string, options ...CallOption) (map[string]any, error) {
	suffix := "/windows"
	if windowClass != "" {
		suffix += "?class=" + url.QueryEscape(windowClass)
	}
	var out map[string]any
	err := s.get(ctx, runtimeID, suffix, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) WindowOp(ctx context.Context, runtimeID string, windowID int, op string, params map[string]any, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"window_id": windowID, "op": op}
	for k, v := range params {
		body[k] = v
	}
	var out map[string]any
	err := s.call(ctx, runtimeID, "/windows/op", body, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Apps(ctx context.Context, runtimeID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.get(ctx, runtimeID, "/apps", &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) LaunchApp(ctx context.Context, runtimeID, app string, params map[string]any, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"app": app}
	for k, v := range params {
		body[k] = v
	}
	var out map[string]any
	err := s.call(ctx, runtimeID, "/apps/launch", body, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Open(ctx context.Context, runtimeID, target string, params map[string]any, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"target": target}
	for k, v := range params {
		body[k] = v
	}
	var out map[string]any
	err := s.call(ctx, runtimeID, "/open", body, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) GetClipboardImage(ctx context.Context, runtimeID string, options ...CallOption) (string, error) {
	var out struct {
		PNGBase64 string `json:"png_base64"`
	}
	err := s.call(ctx, runtimeID, "/clipboard", map[string]any{"op": "get_image"}, &out, options...)
	return out.PNGBase64, err
}
func (s *RuntimeDisplayService) SetClipboardImage(ctx context.Context, runtimeID, pngBase64 string, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/clipboard", map[string]any{"op": "set_image", "png_base64": pngBase64}, nil, options...)
}
func (s *RuntimeDisplayService) A11ySnapshot(ctx context.Context, runtimeID string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/a11y/snapshot", params, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) A11yFind(ctx context.Context, runtimeID string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/a11y/find", params, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) A11yAction(ctx context.Context, runtimeID, op, ref string, params map[string]any, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"op": op, "ref": ref}
	for k, v := range params {
		body[k] = v
	}
	var out map[string]any
	err := s.call(ctx, runtimeID, "/a11y/action", body, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) RecordStart(ctx context.Context, runtimeID string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/recordings", params, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Recordings(ctx context.Context, runtimeID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.get(ctx, runtimeID, "/recordings", &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) Recording(ctx context.Context, runtimeID, recordingID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.get(ctx, runtimeID, "/recordings/"+url.PathEscape(recordingID), &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) RecordStop(ctx context.Context, runtimeID, recordingID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/recordings/"+url.PathEscape(recordingID)+"/stop", nil, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) RecordMark(ctx context.Context, runtimeID, recordingID, label string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/recordings/"+url.PathEscape(recordingID)+"/mark", map[string]any{"label": label}, &out, options...)
	return out, err
}
func (s *RuntimeDisplayService) RecordDelete(ctx context.Context, runtimeID, recordingID string, options ...CallOption) error {
	return s.delete(ctx, runtimeID, "/recordings/"+url.PathEscape(recordingID), options...)
}
func (s *RuntimeDisplayService) ViewControl(ctx context.Context, runtimeID, mode string, options ...CallOption) error {
	return s.call(ctx, runtimeID, "/view/control", map[string]any{"mode": mode}, nil, options...)
}
func (s *RuntimeDisplayService) RecordVideo(ctx context.Context, runtimeID, recordingID string, options ...CallOption) ([]byte, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	return s.client.doBytes(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/display/recordings/"+url.PathEscape(recordingID)+"/video", nil, options...)
}
func (s *RuntimeDisplayService) RecordTrajectory(ctx context.Context, runtimeID, recordingID string, options ...CallOption) ([]byte, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	return s.client.doBytes(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/display/recordings/"+url.PathEscape(recordingID)+"/trajectory", nil, options...)
}

// ArchiveRecording copies the recording's artifacts into durable platform
// storage — audit evidence that survives the runtime.
func (s *RuntimeDisplayService) ArchiveRecording(ctx context.Context, runtimeID, recordingID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.call(ctx, runtimeID, "/recordings/"+url.PathEscape(recordingID)+"/archive", map[string]any{}, &out, options...)
	return out, err
}

// RecordingArchives lists the account's recording archive inventory, newest
// first. Archives outlive the runtimes that produced them.
func (s *RuntimeDisplayService) RecordingArchives(ctx context.Context, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.client.do(ctx, http.MethodGet, agentsService, "recordings", nil, &out, options...)
	return out, err
}

// ArchiveVideo downloads an archived recording's MP4 bytes — retrievable
// after the runtime is destroyed.
func (s *RuntimeDisplayService) ArchiveVideo(ctx context.Context, archiveID string, options ...CallOption) ([]byte, error) {
	return s.client.doBytes(ctx, http.MethodGet, agentsService, "recordings/"+url.PathEscape(archiveID)+"/video", nil, options...)
}

// ArchiveTrajectory downloads an archived recording's event trajectory (ndjson).
func (s *RuntimeDisplayService) ArchiveTrajectory(ctx context.Context, archiveID string, options ...CallOption) ([]byte, error) {
	return s.client.doBytes(ctx, http.MethodGet, agentsService, "recordings/"+url.PathEscape(archiveID)+"/trajectory", nil, options...)
}

// copyBufferSize is one streaming-write unit for artifact downloads. 1 MiB
// amortizes read/write syscalls three orders of magnitude below the
// per-transport-frame default without meaningfully buffering: at line rate a
// megabyte is microseconds of wire time.
const copyBufferSize = 1024 * 1024

// streamArtifactToFile writes an artifact response body to disk in constant
// memory. Artifacts run to multiple gigabytes at the encoder's bitrate
// ceiling over the recording duration cap — buffering whole would let a
// single download OOM the client process. A failed stream removes the
// partial file: an incomplete artifact must never masquerade as a finished
// download. The response body is always closed.
func streamArtifactToFile(resp *http.Response, path string) error {
	defer resp.Body.Close()
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, copyErr := io.CopyBuffer(f, resp.Body, make([]byte, copyBufferSize))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(path)
		return connectionError(copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return connectionError(closeErr)
	}
	return nil
}

// downloadArtifact streams one artifact endpoint to a local file — the
// shared implementation the four download methods forward to.
func (s *RuntimeDisplayService) downloadArtifact(ctx context.Context, path, local string, options ...CallOption) error {
	resp, err := s.client.stream(ctx, http.MethodGet, agentsService, path, nil, options...)
	if err != nil {
		return err
	}
	return streamArtifactToFile(resp, local)
}

// DownloadRecordVideo streams the recording's MP4 to a local file in
// constant memory — prefer over RecordVideo for anything but small clips.
// Parent directories are created; a failed download removes the partial file.
func (s *RuntimeDisplayService) DownloadRecordVideo(ctx context.Context, runtimeID, recordingID, local string, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.downloadArtifact(ctx, "runtime/"+runtimeID+"/display/recordings/"+url.PathEscape(recordingID)+"/video", local, options...)
}

// DownloadRecordTrajectory streams the recording's event trajectory (ndjson)
// to a local file — same constant-memory and partial-file semantics as
// DownloadRecordVideo.
func (s *RuntimeDisplayService) DownloadRecordTrajectory(ctx context.Context, runtimeID, recordingID, local string, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.downloadArtifact(ctx, "runtime/"+runtimeID+"/display/recordings/"+url.PathEscape(recordingID)+"/trajectory", local, options...)
}

// DownloadArchiveVideo streams an archived recording's MP4 to a local file
// in constant memory — retrievable after the runtime is destroyed.
func (s *RuntimeDisplayService) DownloadArchiveVideo(ctx context.Context, archiveID, local string, options ...CallOption) error {
	return s.downloadArtifact(ctx, "recordings/"+url.PathEscape(archiveID)+"/video", local, options...)
}

// DownloadArchiveTrajectory streams an archived recording's event trajectory
// (ndjson) to a local file — same semantics as DownloadArchiveVideo.
func (s *RuntimeDisplayService) DownloadArchiveTrajectory(ctx context.Context, archiveID, local string, options ...CallOption) error {
	return s.downloadArtifact(ctx, "recordings/"+url.PathEscape(archiveID)+"/trajectory", local, options...)
}

// PointerOptions controls coordinate space and keyboard modifiers for display input.
type PointerOptions struct {
	Modifiers       []string
	CoordinateSpace string
}

type ClickOptions struct {
	PointerOptions
	ClickCount int
}

func (s *RuntimeDisplayService) ClickWithOptions(ctx context.Context, runtimeID string, x, y int, button string, input ClickOptions, options ...CallOption) error {
	if button == "" {
		button = "left"
	}
	body := map[string]any{"x": x, "y": y, "button": button}
	if input.ClickCount > 0 {
		body["click_count"] = input.ClickCount
	}
	if len(input.Modifiers) > 0 {
		body["modifiers"] = input.Modifiers
	}
	if input.CoordinateSpace != "" {
		body["coordinate_space"] = input.CoordinateSpace
	}
	return s.call(ctx, runtimeID, "/mouse/click", body, nil, options...)
}

func (s *RuntimeDisplayService) FocusWindow(ctx context.Context, runtimeID string, windowID int, options ...CallOption) (map[string]any, error) {
	return s.WindowOp(ctx, runtimeID, windowID, "focus", nil, options...)
}
func (s *RuntimeDisplayService) CloseWindow(ctx context.Context, runtimeID string, windowID int, options ...CallOption) (map[string]any, error) {
	return s.WindowOp(ctx, runtimeID, windowID, "close", nil, options...)
}
func (s *RuntimeDisplayService) MoveWindow(ctx context.Context, runtimeID string, windowID, x, y int, options ...CallOption) (map[string]any, error) {
	return s.WindowOp(ctx, runtimeID, windowID, "move", map[string]any{"x": x, "y": y}, options...)
}
func (s *RuntimeDisplayService) ResizeWindow(ctx context.Context, runtimeID string, windowID, width, height int, options ...CallOption) (map[string]any, error) {
	return s.WindowOp(ctx, runtimeID, windowID, "resize", map[string]any{"w": width, "h": height}, options...)
}

// DesktopComponent is one declared desktop component's live state.
type DesktopComponent struct {
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Result      string `json:"result"`
	Restarts    int    `json:"restarts"`
	StartedUsec int64  `json:"started_usec"`
}

// DesktopStatus reports whether the desktop session plane is present and the
// state of its components.
type DesktopStatus struct {
	Present    bool               `json:"present"`
	Display    string             `json:"display"`
	User       string             `json:"user"`
	Components []DesktopComponent `json:"components"`
}

// DesktopLogEntry is one journal entry.
type DesktopLogEntry struct {
	Usec       int64  `json:"usec"`
	Unit       string `json:"unit"`
	Priority   int    `json:"priority"`
	Message    string `json:"message"`
	Identifier string `json:"identifier"`
}

// DesktopLogs is one journal page. Feed Cursor back for the next page.
type DesktopLogs struct {
	Entries []DesktopLogEntry `json:"entries"`
	Cursor  string            `json:"cursor"`
}

// Desktop manages long-lived desktop session components and exposes concise
// aliases for the display input APIs.
type RuntimeDesktopService struct{ client *Client }

func (s *RuntimeDesktopService) Components(ctx context.Context, runtimeID string, options ...CallOption) (*DesktopStatus, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out DesktopStatus
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/desktop/status", nil, &out, options...)
	return &out, err
}
func (s *RuntimeDesktopService) Component(ctx context.Context, runtimeID, component, action string, options ...CallOption) (*DesktopComponent, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out DesktopComponent
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/desktop/component", jsonBody{map[string]any{"name": component, "op": action}}, &out, options...)
	return &out, err
}
func (s *RuntimeDesktopService) StartComponent(ctx context.Context, runtimeID, component string, options ...CallOption) (*DesktopComponent, error) {
	return s.Component(ctx, runtimeID, component, "start", options...)
}
func (s *RuntimeDesktopService) StopComponent(ctx context.Context, runtimeID, component string, options ...CallOption) (*DesktopComponent, error) {
	return s.Component(ctx, runtimeID, component, "stop", options...)
}
func (s *RuntimeDesktopService) RestartComponent(ctx context.Context, runtimeID, component string, options ...CallOption) (*DesktopComponent, error) {
	return s.Component(ctx, runtimeID, component, "restart", options...)
}
func (s *RuntimeDesktopService) Logs(ctx context.Context, runtimeID, component string, lines int, options ...CallOption) (*DesktopLogs, error) {
	return s.LogsPage(ctx, runtimeID, component, DesktopLogsOptions{Max: lines}, options...)
}

// DesktopLogsOptions selects one journal page.
type DesktopLogsOptions struct {
	Cursor   string
	Max      int
	Priority string
}

// LogsPage requests a journal page using the API's name/max/priority/cursor
// fields and returns its cursor for the next page.
func (s *RuntimeDesktopService) LogsPage(ctx context.Context, runtimeID, component string, page DesktopLogsOptions, options ...CallOption) (*DesktopLogs, error) {
	body := map[string]any{"name": component}
	if page.Cursor != "" {
		body["cursor"] = page.Cursor
	}
	if page.Max > 0 {
		body["max"] = page.Max
	}
	if page.Priority != "" {
		body["priority"] = page.Priority
	}
	var out DesktopLogs
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/desktop/logs", jsonBody{body}, &out, options...)
	return &out, err
}

func (s *RuntimeDesktopService) display() *RuntimeDisplayService {
	return &RuntimeDisplayService{client: s.client}
}
func (s *RuntimeDesktopService) LeftClick(ctx context.Context, runtimeID string, x, y int, options ...CallOption) error {
	return s.display().ClickWithOptions(ctx, runtimeID, x, y, "left", ClickOptions{}, options...)
}
func (s *RuntimeDesktopService) DoubleClick(ctx context.Context, runtimeID string, x, y int, options ...CallOption) error {
	return s.display().ClickWithOptions(ctx, runtimeID, x, y, "left", ClickOptions{ClickCount: 2}, options...)
}
func (s *RuntimeDesktopService) RightClick(ctx context.Context, runtimeID string, x, y int, options ...CallOption) error {
	return s.display().ClickWithOptions(ctx, runtimeID, x, y, "right", ClickOptions{}, options...)
}
func (s *RuntimeDesktopService) MiddleClick(ctx context.Context, runtimeID string, x, y int, options ...CallOption) error {
	return s.display().ClickWithOptions(ctx, runtimeID, x, y, "middle", ClickOptions{}, options...)
}
func (s *RuntimeDesktopService) MousePress(ctx context.Context, runtimeID string, x, y int, button string, options ...CallOption) error {
	return s.display().MouseDown(ctx, runtimeID, x, y, button, options...)
}
func (s *RuntimeDesktopService) MouseRelease(ctx context.Context, runtimeID string, x, y int, button string, options ...CallOption) error {
	return s.display().MouseUp(ctx, runtimeID, x, y, button, options...)
}
func (s *RuntimeDesktopService) MoveMouse(ctx context.Context, runtimeID string, x, y int, options ...CallOption) error {
	return s.display().Move(ctx, runtimeID, x, y, options...)
}
func (s *RuntimeDesktopService) Write(ctx context.Context, runtimeID, text string, delayMS int, options ...CallOption) error {
	params := map[string]any{}
	if delayMS > 0 {
		params["delay_ms"] = delayMS
	}
	return s.display().Type(ctx, runtimeID, text, params, options...)
}
