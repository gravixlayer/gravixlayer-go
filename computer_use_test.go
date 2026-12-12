package gravixlayer

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestScalePctFor(t *testing.T) {
	if got := ScalePctFor(1920, 1280); got != 66 {
		t.Fatalf("1920→1280 scale_pct = %d, want 66", got)
	}
	if got := ScalePctFor(1024, 1280); got != 100 {
		t.Fatalf("narrow display must never upscale, got %d", got)
	}
	if got := ScalePctFor(0, 1280); got != 100 {
		t.Fatalf("zero width falls back to 100, got %d", got)
	}
}

func TestCaptureSizeMatchesModelFrame(t *testing.T) {
	w, h := CaptureSize(1920, 1080, DefaultCaptureWidth)
	if w != 1267 || h != 712 {
		t.Fatalf("capture size = %dx%d, want 1267x712", w, h)
	}
}

func TestSplitChordNormalizesKeysyms(t *testing.T) {
	keys := SplitChord("ctrl+shift+t")
	if len(keys) != 3 || keys[0] != "ctrl" || keys[1] != "shift" || keys[2] != "t" {
		t.Fatalf("split chord = %v", keys)
	}
	if KeyName("enter") != "Return" || KeyName("ENTER") != "Return" || KeyName("esc") != "Escape" {
		t.Fatal("key aliases must normalize provider variants onto X11 keysyms")
	}
}

func TestAnthropicToolSchemaShape(t *testing.T) {
	d := NewAnthropicComputerDriver(nil, "rt", 1920, 1080, 0)
	tool := d.Tool()
	if tool["type"] != AnthropicToolType || tool["name"] != "computer" {
		t.Fatalf("tool schema = %v", tool)
	}
	if tool["display_width_px"] != d.Width || tool["display_height_px"] != d.Height {
		t.Fatal("schema geometry must be the capture frame, not the framebuffer")
	}
	if d.Width > DefaultCaptureWidth {
		t.Fatal("capture must fit inside the model's token budget width")
	}
}

func TestMapAnthropicActionClicks(t *testing.T) {
	for action, button := range map[string]string{"left_click": "left", "right_click": "right", "middle_click": "middle"} {
		out, err := MapAnthropicAction(map[string]any{"action": action, "coordinate": []any{100.0, 200.0}})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		mouse := out[0]["mouse"].(map[string]any)
		if out[0]["kind"] != "click" || mouse["button"] != button || mouse["x"] != 100 || mouse["y"] != 200 {
			t.Fatalf("%s mapped to %v", action, out[0])
		}
		if out[0]["coordinate_space"] != "screenshot" {
			t.Fatal("positional inputs must carry coordinate_space screenshot — the platform inverse-maps")
		}
	}
	out, err := MapAnthropicAction(map[string]any{"action": "double_click", "coordinate": []any{1.0, 2.0}})
	if err != nil || out[0]["mouse"].(map[string]any)["click_count"] != 2 {
		t.Fatalf("double_click = %v err %v", out, err)
	}
	out, err = MapAnthropicAction(map[string]any{"action": "triple_click", "coordinate": []any{1.0, 2.0}})
	if err != nil || out[0]["mouse"].(map[string]any)["click_count"] != 3 {
		t.Fatalf("triple_click = %v err %v", out, err)
	}
}

func TestMapAnthropicActionDragUsesStartCoordinate(t *testing.T) {
	out, err := MapAnthropicAction(map[string]any{
		"action":           "left_click_drag",
		"coordinate":       []any{300.0, 400.0},
		"start_coordinate": []any{10.0, 20.0},
	})
	if err != nil {
		t.Fatal(err)
	}
	mouse := out[0]["mouse"].(map[string]any)
	if mouse["x"] != 10 || mouse["y"] != 20 || mouse["to_x"] != 300 || mouse["to_y"] != 400 {
		t.Fatalf("drag = %v", mouse)
	}
}

func TestMapAnthropicActionKeyAndType(t *testing.T) {
	out, err := MapAnthropicAction(map[string]any{"action": "key", "text": "ctrl+l"})
	if err != nil {
		t.Fatal(err)
	}
	key := out[0]["key"].(map[string]any)
	keys, _ := key["keys"].([]string)
	if len(keys) != 2 || keys[0] != "ctrl" || keys[1] != "l" {
		t.Fatalf("key chord = %v", key)
	}
	out, err = MapAnthropicAction(map[string]any{"action": "type", "text": "hello"})
	if err != nil || out[0]["key"].(map[string]any)["text"] != "hello" {
		t.Fatalf("type = %v err %v", out, err)
	}
}

func TestMapAnthropicActionScrollDirections(t *testing.T) {
	out, err := MapAnthropicAction(map[string]any{
		"action": "scroll", "scroll_direction": "up", "scroll_amount": 2.0,
		"coordinate": []any{0.0, 0.0},
	})
	if err != nil {
		t.Fatal(err)
	}
	mouse := out[0]["mouse"].(map[string]any)
	if mouse["dy"] != -240 {
		t.Fatalf("scroll up 2 = dy %v, want -240", mouse["dy"])
	}
	out, _ = MapAnthropicAction(map[string]any{"action": "scroll", "scroll_direction": "down", "scroll_amount": 1.0, "coordinate": []any{0.0, 0.0}})
	if out[0]["mouse"].(map[string]any)["dy"] != 120 {
		t.Fatal("scroll down must be positive dy")
	}
}

func TestMapAnthropicActionScreenshotIsObservationStep(t *testing.T) {
	out, err := MapAnthropicAction(map[string]any{"action": "screenshot"})
	if err != nil || out[0]["kind"] != "wait" {
		t.Fatalf("screenshot must ride a zero-effect step, got %v err %v", out, err)
	}
}

func TestMapAnthropicActionUnknownRaises(t *testing.T) {
	if _, err := MapAnthropicAction(map[string]any{"action": "teleport"}); err == nil {
		t.Fatal("unknown actions must error — a dropped action corrupts the loop")
	}
}

func TestOpenAIToolSchemaShape(t *testing.T) {
	d := NewOpenAIComputerDriver(nil, "rt", 1920, 1080, 0)
	tool := d.Tool()
	if tool["type"] != OpenAIToolType || tool["environment"] != "linux" {
		t.Fatalf("tool schema = %v", tool)
	}
}

func TestMapOpenAIActionShapes(t *testing.T) {
	out, err := MapOpenAIAction(map[string]any{"type": "click", "x": 5.0, "y": 6.0, "button": "right"})
	if err != nil || out[0]["mouse"].(map[string]any)["button"] != "right" {
		t.Fatalf("click = %v err %v", out, err)
	}
	out, err = MapOpenAIAction(map[string]any{"type": "click", "x": 5.0, "y": 6.0, "button": "weird"})
	if err != nil || out[0]["mouse"].(map[string]any)["button"] != "left" {
		t.Fatal("unknown buttons must fall back to left")
	}
	out, err = MapOpenAIAction(map[string]any{"type": "drag", "path": []any{
		map[string]any{"x": 1.0, "y": 2.0}, map[string]any{"x": 3.0, "y": 4.0},
	}})
	if err != nil {
		t.Fatal(err)
	}
	mouse := out[0]["mouse"].(map[string]any)
	if mouse["x"] != 1 || mouse["to_x"] != 3 || mouse["to_y"] != 4 {
		t.Fatalf("drag = %v", mouse)
	}
	if _, err := MapOpenAIAction(map[string]any{"type": "drag"}); err == nil {
		t.Fatal("pathless drag must error")
	}
	out, err = MapOpenAIAction(map[string]any{"type": "keypress", "keys": []any{"ctrl", "l"}})
	if err != nil {
		t.Fatal(err)
	}
	if out[0]["kind"] != "hotkey" {
		t.Fatalf("multi-key keypress must map to hotkey, got %v", out[0]["kind"])
	}
	out, err = MapOpenAIAction(map[string]any{"type": "keypress", "keys": []any{"Return"}})
	if err != nil {
		t.Fatal(err)
	}
	if out[0]["kind"] != "press" {
		t.Fatalf("single-key keypress must map to press, got %v", out[0]["kind"])
	}
	if _, err := MapOpenAIAction(map[string]any{"type": "teleport"}); err == nil {
		t.Fatal("unknown types must error")
	}
}

func TestDriverExecuteRoundTrip(t *testing.T) {
	var gotBody map[string]any
	c, cleanup := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/display/act") {
			gotBody = decodeBody(t, r)
			writeJSON(t, w, 200, map[string]any{
				"settled": true, "rev": 7,
				"screenshot": map[string]any{"data": "aGVsbG8", "format": "png"},
			})
			return
		}
		writeJSON(t, w, 404, map[string]any{"error": "no"})
	}))
	defer cleanup()
	d := NewAnthropicComputerDriver(c.Runtime.Display, testRuntimeID, 1920, 1080, 0)
	res, err := d.Execute(context.Background(), map[string]any{"action": "left_click", "coordinate": []any{50.0, 60.0}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || res.Rev != 7 || res.Image != "aGVsbG8" {
		t.Fatalf("result = %+v", res)
	}
	actions, _ := gotBody["actions"].([]any)
	if len(actions) != 1 {
		t.Fatalf("act body = %v", gotBody)
	}
	obs, _ := gotBody["observe"].(map[string]any)
	if obs["format"] != "png" || obs["max_width"] == nil {
		t.Fatalf("observation must ride the same round trip, got %v", gotBody)
	}
}
