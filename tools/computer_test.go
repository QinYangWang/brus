package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/plugins/osinput"
)

type mockComputer struct {
	wins         []ComputerWindow
	img          image.Image
	displayW     float64
	displayH     float64
	lastWindowID uint64
	events       []string
	lastClick    osinput.ClickOptions
	lastScroll   osinput.ScrollOptions
	lastMods     osinput.Mod
	lastTyped    string
}

func (m *mockComputer) Windows(context.Context) ([]ComputerWindow, error) {
	return m.wins, nil
}
func (m *mockComputer) Capture(_ context.Context, windowID uint64) (image.Image, error) {
	m.lastWindowID = windowID
	return m.img, nil
}
func (m *mockComputer) MainDisplaySize() (float64, float64, error) {
	return m.displayW, m.displayH, nil
}
func (m *mockComputer) Move(x, y float64) error {
	m.events = append(m.events, "move")
	return nil
}
func (m *mockComputer) Click(x, y float64, opts osinput.ClickOptions) error {
	m.events = append(m.events, "click")
	m.lastClick = opts
	return nil
}
func (m *mockComputer) Drag(fromX, fromY, toX, toY float64, steps int) error {
	m.events = append(m.events, "drag")
	return nil
}
func (m *mockComputer) Scroll(x, y float64, dx, dy int, opts osinput.ScrollOptions) error {
	m.events = append(m.events, "scroll")
	m.lastScroll = opts
	return nil
}
func (m *mockComputer) KeyTap(key string, mods osinput.Mod) error {
	m.events = append(m.events, "key:"+key)
	m.lastMods = mods
	return nil
}
func (m *mockComputer) Type(text string) error {
	m.events = append(m.events, "type")
	m.lastTyped = text
	return nil
}

func syntheticImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y += 8 {
		for x := 0; x < w; x += 8 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 180, A: 255})
		}
	}
	return img
}

func TestComputerTools(t *testing.T) {
	mock := &mockComputer{
		wins:     []ComputerWindow{{ID: 42, App: "Terminal", Title: "zsh", X: 10, Y: 20, Width: 800, Height: 600}},
		img:      syntheticImage(2560, 1440),
		displayW: 1280,
		displayH: 720,
	}
	reg := Computer(mock)
	eng := agent.Engine{Tools: reg}

	if reg["computer_windows"].Replay != agent.Safe || reg["computer_screenshot"].Replay != agent.Safe {
		t.Fatal("read-only computer tools must use agent.Safe")
	}
	if reg["computer_action"].Replay != agent.Never {
		t.Fatal("computer_action must use agent.Never")
	}

	// computer_windows
	winMsg := eng.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "w1", Function: ai.Function{Name: "computer_windows", Arguments: "{}"}}, false)
	var winResp struct {
		DisplayWidth  float64          `json:"display_width"`
		DisplayHeight float64          `json:"display_height"`
		Windows       []ComputerWindow `json:"windows"`
	}
	if err := json.Unmarshal([]byte(winMsg.Content), &winResp); err != nil {
		t.Fatalf("bad windows json %q: %v", winMsg.Content, err)
	}
	if winResp.DisplayWidth != 1280 || winResp.DisplayHeight != 720 || len(winResp.Windows) != 1 || winResp.Windows[0].ID != 42 {
		t.Fatalf("unexpected windows response: %+v", winResp)
	}

	// computer_screenshot default downscale (2560x1440 -> 1280x720)
	shotMsg := eng.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "s1", Function: ai.Function{Name: "computer_screenshot", Arguments: `{"window_id":42}`}}, false)
	if mock.lastWindowID != 42 || len(shotMsg.Images) != 1 || shotMsg.Images[0].MediaType != "image/jpeg" {
		t.Fatalf("unexpected screenshot result: %+v (len=%d)", shotMsg.Content, len(shotMsg.Images))
	}
	rawJPG, err := base64.StdEncoding.DecodeString(shotMsg.Images[0].Base64)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(rawJPG))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 1280 || decoded.Bounds().Dy() != 720 {
		t.Fatalf("expected 1280x720 screenshot, got %v", decoded.Bounds())
	}
	var shotMeta map[string]float64
	if err := json.Unmarshal([]byte(shotMsg.Content), &shotMeta); err != nil {
		t.Fatal(err)
	}
	if shotMeta["scale_x"] != 1 || shotMeta["scale_y"] != 1 {
		t.Fatalf("unexpected scale metadata: %+v", shotMeta)
	}

	// max_width clamping below 320
	clamped := eng.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "s2", Function: ai.Function{Name: "computer_screenshot", Arguments: `{"max_width":10}`}}, false)
	rawClamped, _ := base64.StdEncoding.DecodeString(clamped.Images[0].Base64)
	dc, _ := jpeg.Decode(bytes.NewReader(rawClamped))
	if dc.Bounds().Dx() != 320 {
		t.Fatalf("expected clamped width 320, got %d", dc.Bounds().Dx())
	}

	// computer_action requires approval
	denied := eng.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "a0", Function: ai.Function{Name: "computer_action", Arguments: `{"action":"click","x":10,"y":20}`}}, false)
	if !strings.Contains(denied.Content, "permission denied") || len(mock.events) != 0 {
		t.Fatalf("unapproved action must be denied: %+v events=%v", denied, mock.events)
	}

	// Execute all 6 actions when approved
	for _, tc := range []struct {
		id, args string
	}{
		{"a1", `{"action":"move","x":10,"y":20}`},
		{"a2", `{"action":"click","x":10,"y":20,"button":"right","clicks":2,"mods":["shift"]}`},
		{"a3", `{"action":"drag","x":1,"y":2,"to_x":30,"to_y":40,"steps":5}`},
		{"a4", `{"action":"scroll","x":10,"y":20,"dx":1,"dy":-3,"pixels":true}`},
		{"a5", `{"action":"key","key":"c","mods":["ctrl"]}`},
		{"a6", `{"action":"type","text":"secret-value"}`},
	} {
		msg := eng.Invoke(t.Context(), t.TempDir(), ai.Call{ID: tc.id, Function: ai.Function{Name: "computer_action", Arguments: tc.args}}, true)
		if strings.HasPrefix(msg.Content, "error:") {
			t.Fatalf("action %s failed: %s", tc.id, msg.Content)
		}
		if tc.id == "a6" && strings.Contains(msg.Content, "secret-value") {
			t.Fatalf("type action must not echo typed text: %s", msg.Content)
		}
	}
	if len(mock.events) != 6 || mock.lastClick.Button != osinput.Right || mock.lastClick.Count != 2 || !mock.lastScroll.Pixels || mock.lastMods != osinput.ModCtrl || mock.lastTyped != "secret-value" {
		t.Fatalf("unexpected recorded events: %v click=%+v scroll=%+v mods=%v", mock.events, mock.lastClick, mock.lastScroll, mock.lastMods)
	}

	// Invalid actions/arguments fail cleanly
	for _, bad := range []string{
		`{"action":"click","x":10}`,
		`{"action":"click","x":10,"y":20,"button":"thumb"}`,
		`{"action":"dance"}`,
		`{"action":"type"}`,
	} {
		msg := eng.Invoke(t.Context(), t.TempDir(), ai.Call{ID: "bad", Function: ai.Function{Name: "computer_action", Arguments: bad}}, true)
		if !strings.HasPrefix(msg.Content, "error:") {
			t.Fatalf("expected error for %s, got %s", bad, msg.Content)
		}
	}
}
