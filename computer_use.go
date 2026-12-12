package gravixlayer

// Computer-use driver adapters — a model provider's computer-use tool schema
// onto the runtime display surface. Two facts shape the design:
//
//   - The model thinks in screenshot pixels. The platform inverse-maps them:
//     every input the driver sends carries coordinate_space "screenshot" and
//     the guest maps coordinates back through the capture transform — the
//     driver never scales anything itself.
//   - One agent step is one round trip: actions + settle + observation ride
//     a single Act call, which is what the primitive exists for.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// DefaultCaptureWidth is the pixel width screenshots are scaled to for model
// consumption — inside vision token budgets while leaving UI text legible.
const DefaultCaptureWidth = 1280

// ScalePctFor yields the scale_pct producing ~captureWidth pixels for a
// display of displayWidth — floor at 1 so narrow displays never upscale.
func ScalePctFor(displayWidth, captureWidth int) int {
	if displayWidth <= 0 {
		return 100
	}
	pct := captureWidth * 100 / displayWidth
	if pct < 1 {
		return 1
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// CaptureSize reports the pixel dimensions the model will see given the
// scaling — advertised in the tool schema so the model's frame matches reality.
func CaptureSize(displayWidth, displayHeight, captureWidth int) (int, int) {
	pct := ScalePctFor(displayWidth, captureWidth)
	w := displayWidth * pct / 100
	h := displayHeight * pct / 100
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

func inputAction(kind string, mouse, key map[string]any, ms int) map[string]any {
	a := map[string]any{"kind": kind}
	if mouse != nil {
		a["mouse"] = mouse
		a["coordinate_space"] = "screenshot"
	}
	if key != nil {
		a["key"] = key
	}
	if ms != 0 {
		a["ms"] = ms
	}
	return a
}

func observeShot(captureWidth int) map[string]any {
	// png — lossless: JPEG artifacts measurably degrade OCR of UI text.
	return map[string]any{"format": "png", "max_width": captureWidth}
}

func b64Image(result map[string]any) string {
	shot, _ := result["screenshot"].(map[string]any)
	data, _ := shot["data"].(string)
	if data == "" {
		data, _ = shot["png"].(string)
	}
	return data
}

// keyAliases normalizes a model's key name onto the X11 keysym form the
// display input expects — providers emit Return/enter/ENTER variants.
var keyAliases = map[string]string{
	"enter": "Return", "return": "Return", "esc": "Escape", "escape": "Escape",
	"tab": "Tab", "space": "space", "backspace": "BackSpace", "delete": "Delete",
	"up": "Up", "down": "Down", "left": "Left", "right": "Right",
	"home": "Home", "end": "End", "pageup": "Page_Up", "page_up": "Page_Up",
	"pagedown": "Page_Down", "page_down": "Page_Down",
}

// KeyName normalizes one key name onto the X11 keysym form.
func KeyName(text string) string {
	if v, ok := keyAliases[strings.ToLower(text)]; ok {
		return v
	}
	return text
}

// SplitChord maps "ctrl+l" / "ctrl+shift+t" onto the keys list the input expects.
func SplitChord(text string) []string {
	var out []string
	for _, p := range strings.Split(text, "+") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, KeyName(p))
		}
	}
	return out
}

func intOf(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

func xyOf(v any) (int, int) {
	arr, _ := v.([]any)
	if len(arr) < 2 {
		return 0, 0
	}
	return intOf(arr[0]), intOf(arr[1])
}

// DriverResult is one executed step — image is the base64 png observation.
type DriverResult struct {
	Settled bool   `json:"settled"`
	Rev     int    `json:"rev"`
	Image   string `json:"image,omitempty"`
}

func shapeResult(r map[string]any) DriverResult {
	settled, _ := r["settled"].(bool)
	return DriverResult{Settled: settled, Rev: intOf(r["rev"]), Image: b64Image(r)}
}

// ── Anthropic computer-use ──────────────────────────────────────────────────

// AnthropicToolType is the provider's tool type token for the schema version
// this driver implements — batched actions, scroll_direction, wait.
const AnthropicToolType = "computer_20250124"

// MapAnthropicAction converts one provider action (kwargs in wire form) into
// the input batch for one Act step. Unknown actions error rather than
// silently no-op: a driver that drops actions corrupts the loop's state machine.
func MapAnthropicAction(input map[string]any) ([]map[string]any, error) {
	action := strOf(input["action"])
	x, y := xyOf(input["coordinate"])
	switch action {
	case "screenshot", "cursor_position":
		// A zero-effect input still rides the full step — settle plus
		// observation — so the reply carries fresh pixels either way.
		return []map[string]any{inputAction("wait", nil, nil, 1)}, nil
	case "left_click":
		return []map[string]any{inputAction("click", map[string]any{"x": x, "y": y, "button": "left"}, nil, 0)}, nil
	case "right_click":
		return []map[string]any{inputAction("click", map[string]any{"x": x, "y": y, "button": "right"}, nil, 0)}, nil
	case "middle_click":
		return []map[string]any{inputAction("click", map[string]any{"x": x, "y": y, "button": "middle"}, nil, 0)}, nil
	case "double_click":
		return []map[string]any{inputAction("click", map[string]any{"x": x, "y": y, "button": "left", "click_count": 2}, nil, 0)}, nil
	case "triple_click":
		return []map[string]any{inputAction("click", map[string]any{"x": x, "y": y, "button": "left", "click_count": 3}, nil, 0)}, nil
	case "mouse_move":
		return []map[string]any{inputAction("move", map[string]any{"x": x, "y": y}, nil, 0)}, nil
	case "left_click_drag":
		sx, sy := xyOf(input["start_coordinate"])
		if sx == 0 && sy == 0 {
			sx, sy = x, y
		}
		return []map[string]any{inputAction("drag", map[string]any{"x": sx, "y": sy, "to_x": x, "to_y": y}, nil, 0)}, nil
	case "type":
		return []map[string]any{inputAction("type", nil, map[string]any{"text": strOf(input["text"])}, 0)}, nil
	case "key":
		keys := SplitChord(strOf(input["text"]))
		if len(keys) == 1 {
			return []map[string]any{inputAction("press", nil, map[string]any{"key": keys[0]}, 0)}, nil
		}
		return []map[string]any{inputAction("hotkey", nil, map[string]any{"keys": keys}, 0)}, nil
	case "scroll":
		amount := intOf(input["scroll_amount"])
		if amount == 0 {
			amount = 3
		}
		dx, dy := 0, 0
		switch strings.ToLower(strOf(input["scroll_direction"])) {
		case "down", "":
			dy = amount * 120
		case "up":
			dy = -amount * 120
		case "right":
			dx = amount * 120
		case "left":
			dx = -amount * 120
		}
		return []map[string]any{inputAction("scroll", map[string]any{"x": x, "y": y, "dx": dx, "dy": dy}, nil, 0)}, nil
	case "wait":
		ms := intOf(input["duration"])
		if f, ok := input["duration"].(float64); ok {
			ms = int(f * 1000)
		}
		if ms == 0 {
			ms = 1000
		}
		return []map[string]any{inputAction("wait", nil, nil, ms)}, nil
	}
	return nil, fmt.Errorf("unsupported computer-use action %q", action)
}

// AnthropicComputerDriver adapts the Anthropic computer-use tool onto the
// runtime display — schema in the provider's shape, Execute in one round trip.
type AnthropicComputerDriver struct {
	Display      *RuntimeDisplayService
	RuntimeID    string
	CaptureWidth int
	Width        int
	Height       int
}

// NewAnthropicComputerDriver binds the driver to a runtime's display.
// displayWidth/displayHeight are the live framebuffer geometry.
func NewAnthropicComputerDriver(display *RuntimeDisplayService, runtimeID string, displayWidth, displayHeight, captureWidth int) *AnthropicComputerDriver {
	if captureWidth <= 0 {
		captureWidth = DefaultCaptureWidth
	}
	w, h := CaptureSize(displayWidth, displayHeight, captureWidth)
	return &AnthropicComputerDriver{Display: display, RuntimeID: runtimeID, CaptureWidth: captureWidth, Width: w, Height: h}
}

// Tool is the tool schema to register with the provider — geometry is the
// capture frame the model will actually see.
func (d *AnthropicComputerDriver) Tool() map[string]any {
	return map[string]any{
		"type":              AnthropicToolType,
		"name":              "computer",
		"display_width_px":  d.Width,
		"display_height_px": d.Height,
	}
}

// Execute runs one provider action — inputs + settle + observation in one
// round trip. input is the tool-use input object in wire form.
func (d *AnthropicComputerDriver) Execute(ctx context.Context, input map[string]any, options ...CallOption) (DriverResult, error) {
	actions, err := MapAnthropicAction(input)
	if err != nil {
		return DriverResult{}, err
	}
	r, err := d.Display.Act(ctx, d.RuntimeID, actions, map[string]any{"observe": observeShot(d.CaptureWidth)}, options...)
	if err != nil {
		return DriverResult{}, err
	}
	return shapeResult(r), nil
}

// ── OpenAI computer-use ─────────────────────────────────────────────────────

// OpenAIToolType is the provider's tool type token this driver implements.
const OpenAIToolType = "computer_use_preview"

// MapOpenAIAction converts one computer_call action object into the input
// batch for one step. Unknown types error — dropping an action corrupts the loop.
func MapOpenAIAction(act map[string]any) ([]map[string]any, error) {
	kind := strOf(act["type"])
	x, y := intOf(act["x"]), intOf(act["y"])
	switch kind {
	case "screenshot":
		return []map[string]any{inputAction("wait", nil, nil, 1)}, nil
	case "wait":
		ms := intOf(act["ms"])
		if ms == 0 {
			ms = 1000
		}
		return []map[string]any{inputAction("wait", nil, nil, ms)}, nil
	case "click":
		button := strings.ToLower(strOf(act["button"]))
		switch button {
		case "left", "right", "middle":
		default:
			button = "left"
		}
		return []map[string]any{inputAction("click", map[string]any{"x": x, "y": y, "button": button}, nil, 0)}, nil
	case "double_click":
		return []map[string]any{inputAction("click", map[string]any{"x": x, "y": y, "button": "left", "click_count": 2}, nil, 0)}, nil
	case "move":
		return []map[string]any{inputAction("move", map[string]any{"x": x, "y": y}, nil, 0)}, nil
	case "scroll":
		return []map[string]any{inputAction("scroll", map[string]any{
			"x": x, "y": y, "dx": intOf(act["scroll_x"]), "dy": intOf(act["scroll_y"]),
		}, nil, 0)}, nil
	case "type":
		return []map[string]any{inputAction("type", nil, map[string]any{"text": strOf(act["text"])}, 0)}, nil
	case "keypress":
		var keys []string
		if arr, _ := act["keys"].([]any); len(arr) > 0 {
			for _, k := range arr {
				keys = append(keys, fmt.Sprint(k))
			}
		}
		if len(keys) == 1 {
			return []map[string]any{inputAction("press", nil, map[string]any{"key": keys[0]}, 0)}, nil
		}
		keylist := make([]any, len(keys))
		for i, k := range keys {
			keylist[i] = k
		}
		return []map[string]any{inputAction("hotkey", nil, map[string]any{"keys": keylist}, 0)}, nil
	case "drag":
		path, _ := act["path"].([]any)
		if len(path) == 0 {
			return nil, fmt.Errorf("drag action carries no path")
		}
		start, _ := path[0].(map[string]any)
		end, _ := path[len(path)-1].(map[string]any)
		return []map[string]any{inputAction("drag", map[string]any{
			"x": intOf(start["x"]), "y": intOf(start["y"]),
			"to_x": intOf(end["x"]), "to_y": intOf(end["y"]),
		}, nil, 0)}, nil
	}
	return nil, fmt.Errorf("unsupported computer-use action type %q", kind)
}

// OpenAIComputerDriver adapts the OpenAI computer-use-preview tool onto the
// runtime display.
type OpenAIComputerDriver struct {
	Display      *RuntimeDisplayService
	RuntimeID    string
	CaptureWidth int
	Width        int
	Height       int
}

// NewOpenAIComputerDriver binds the driver to a runtime's display.
func NewOpenAIComputerDriver(display *RuntimeDisplayService, runtimeID string, displayWidth, displayHeight, captureWidth int) *OpenAIComputerDriver {
	if captureWidth <= 0 {
		captureWidth = DefaultCaptureWidth
	}
	w, h := CaptureSize(displayWidth, displayHeight, captureWidth)
	return &OpenAIComputerDriver{Display: display, RuntimeID: runtimeID, CaptureWidth: captureWidth, Width: w, Height: h}
}

// Tool is the tool schema for the responses API — environment is the guest's
// actual desktop OS family.
func (d *OpenAIComputerDriver) Tool() map[string]any {
	return map[string]any{
		"type":           OpenAIToolType,
		"display_width":  d.Width,
		"display_height": d.Height,
		"environment":    "linux",
	}
}

// Execute runs one computer_call action — inputs + settle + observation in
// one round trip.
func (d *OpenAIComputerDriver) Execute(ctx context.Context, act map[string]any, options ...CallOption) (DriverResult, error) {
	actions, err := MapOpenAIAction(act)
	if err != nil {
		return DriverResult{}, err
	}
	r, err := d.Display.Act(ctx, d.RuntimeID, actions, map[string]any{"observe": observeShot(d.CaptureWidth)}, options...)
	if err != nil {
		return DriverResult{}, err
	}
	return shapeResult(r), nil
}
