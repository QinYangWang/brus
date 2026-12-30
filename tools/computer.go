package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/plugins/osinput"
	"github.com/egoist/mygo/plugins/screencapture"
	"golang.org/x/image/draw"
)

const (
	defaultScreenshotMaxWidth = 1280
	minScreenshotMaxWidth     = 320
	maxScreenshotMaxWidth     = 2560
	screenshotJPEGQuality     = 80
)

// ComputerWindow describes a capturable desktop window in logical coordinates.
type ComputerWindow struct {
	ID     uint64  `json:"id"`
	App    string  `json:"app"`
	Title  string  `json:"title"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ComputerBackend abstracts screen capture and synthetic OS input so tests run
// offline without touching real desktop devices.
type ComputerBackend interface {
	Windows(ctx context.Context) ([]ComputerWindow, error)
	Capture(ctx context.Context, windowID uint64) (image.Image, error)
	MainDisplaySize() (width, height float64, err error)
	Move(x, y float64) error
	Click(x, y float64, opts osinput.ClickOptions) error
	Drag(fromX, fromY, toX, toY float64, steps int) error
	Scroll(x, y float64, dx, dy int, opts osinput.ScrollOptions) error
	KeyTap(key string, mods osinput.Mod) error
	Type(text string) error
}

type systemComputer struct{}

// SystemComputer returns the default backend backed by MyGo's screencapture
// plugin and Brus's zero-CGO osinput plugin. It never calls mygo.Screen.Displays,
// so it is safe to use in headless CLI and server processes.
func SystemComputer() ComputerBackend { return systemComputer{} }

func (systemComputer) Windows(ctx context.Context) ([]ComputerWindow, error) {
	if !screencapture.Access() {
		return nil, screencapture.ErrDenied
	}
	wins, err := screencapture.Windows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ComputerWindow, len(wins))
	for i, w := range wins {
		out[i] = ComputerWindow{
			ID:     w.ID,
			App:    w.App,
			Title:  w.Title,
			X:      float64(w.Bounds.X),
			Y:      float64(w.Bounds.Y),
			Width:  float64(w.Bounds.Width),
			Height: float64(w.Bounds.Height),
		}
	}
	return out, nil
}

func (systemComputer) Capture(ctx context.Context, windowID uint64) (image.Image, error) {
	if !screencapture.Access() {
		return nil, screencapture.ErrDenied
	}
	src := screencapture.DisplaySource(0)
	if windowID != 0 {
		src = screencapture.WindowSource(windowID)
	}
	return screencapture.Capture(ctx, src, screencapture.Options{})
}

func (systemComputer) MainDisplaySize() (float64, float64, error) {
	return osinput.MainDisplaySize()
}

func (systemComputer) Move(x, y float64) error { return osinput.Move(x, y) }

func (systemComputer) Click(x, y float64, opts osinput.ClickOptions) error {
	return osinput.Click(x, y, opts)
}

func (systemComputer) Drag(fromX, fromY, toX, toY float64, steps int) error {
	return osinput.Drag(fromX, fromY, toX, toY, steps)
}

func (systemComputer) Scroll(x, y float64, dx, dy int, opts osinput.ScrollOptions) error {
	return osinput.Scroll(x, y, dx, dy, opts)
}

func (systemComputer) KeyTap(key string, mods osinput.Mod) error {
	return osinput.KeyTap(key, mods)
}

func (systemComputer) Type(text string) error { return osinput.Type(text) }

// Computer returns opt-in desktop inspection and control tools.
// Read-only tools (computer_windows, computer_screenshot) use agent.Safe;
// computer_action uses agent.Never so every input event requires explicit
// approval and is never auto-replayed after a crash.
func Computer(b ComputerBackend) map[string]agent.Tool {
	if b == nil {
		b = SystemComputer()
	}
	return map[string]agent.Tool{
		"computer_windows": {
			Name:        "computer_windows",
			Description: "List capturable desktop windows and the main display logical size",
			Parameters: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Replay: agent.Safe,
			Execute: func(ctx context.Context, _, _ string, _ func(string)) (agent.ToolResult, error) {
				dw, dh, err := b.MainDisplaySize()
				if err != nil {
					return agent.ToolResult{}, err
				}
				wins, err := b.Windows(ctx)
				if err != nil {
					return agent.ToolResult{}, err
				}
				raw, err := json.Marshal(map[string]any{
					"display_width":  dw,
					"display_height": dh,
					"windows":        wins,
				})
				if err != nil {
					return agent.ToolResult{}, err
				}
				return agent.ToolResult{Content: string(raw)}, nil
			},
		},
		"computer_screenshot": {
			Name:        "computer_screenshot",
			Description: "Capture a screenshot of the main display (window_id=0) or a specific window and return it as a JPEG image with coordinate scaling metadata",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"window_id": map[string]any{"type": "integer", "description": "Optional window ID from computer_windows; 0 captures the main display"},
					"max_width": map[string]any{"type": "integer", "description": "Maximum image width in pixels (default 1280, clamped to 320..2560)"},
				},
				"additionalProperties": false,
			},
			Replay: agent.Safe,
			Execute: func(ctx context.Context, _, raw string, _ func(string)) (agent.ToolResult, error) {
				var args struct {
					WindowID uint64 `json:"window_id"`
					MaxWidth int    `json:"max_width"`
				}
				if strings.TrimSpace(raw) != "" && strings.TrimSpace(raw) != "{}" {
					if err := json.Unmarshal([]byte(raw), &args); err != nil {
						return agent.ToolResult{}, err
					}
				}
				maxW := args.MaxWidth
				if maxW <= 0 {
					maxW = defaultScreenshotMaxWidth
				}
				maxW = max(minScreenshotMaxWidth, min(maxScreenshotMaxWidth, maxW))

				img, err := b.Capture(ctx, args.WindowID)
				if err != nil {
					return agent.ToolResult{}, err
				}
				if img == nil || img.Bounds().Empty() {
					return agent.ToolResult{}, errors.New("empty screenshot image")
				}
				dw, dh, err := b.MainDisplaySize()
				if err != nil {
					return agent.ToolResult{}, err
				}
				scaled := downscaleImage(img, maxW)
				var buf bytes.Buffer
				if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: screenshotJPEGQuality}); err != nil {
					return agent.ToolResult{}, err
				}
				iw := scaled.Bounds().Dx()
				ih := scaled.Bounds().Dy()
				meta, err := json.Marshal(map[string]any{
					"window_id":      args.WindowID,
					"display_width":  dw,
					"display_height": dh,
					"image_width":    iw,
					"image_height":   ih,
					"scale_x":        dw / float64(max(1, iw)),
					"scale_y":        dh / float64(max(1, ih)),
				})
				if err != nil {
					return agent.ToolResult{}, err
				}
				return agent.ToolResult{
					Content: string(meta),
					Images:  []ai.ImageContent{ai.NewImageContent(base64.StdEncoding.EncodeToString(buf.Bytes()), "image/jpeg")},
				}, nil
			},
		},
		"computer_action": {
			Name:        "computer_action",
			Description: "Perform one synthetic mouse or keyboard action using logical display coordinates. Requires explicit approval.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"move", "click", "drag", "scroll", "key", "type"}},
					"x":      map[string]any{"type": "number"},
					"y":      map[string]any{"type": "number"},
					"to_x":   map[string]any{"type": "number"},
					"to_y":   map[string]any{"type": "number"},
					"steps":  map[string]any{"type": "integer"},
					"button": map[string]any{"type": "string", "enum": []string{"left", "right", "middle"}},
					"clicks": map[string]any{"type": "integer"},
					"dx":     map[string]any{"type": "integer"},
					"dy":     map[string]any{"type": "integer"},
					"pixels": map[string]any{"type": "boolean"},
					"key":    map[string]any{"type": "string"},
					"mods":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"text":   map[string]any{"type": "string"},
				},
				"required":             []string{"action"},
				"additionalProperties": false,
			},
			Replay: agent.Never,
			Execute: func(_ context.Context, _, raw string, _ func(string)) (agent.ToolResult, error) {
				var args struct {
					Action string   `json:"action"`
					X      *float64 `json:"x"`
					Y      *float64 `json:"y"`
					ToX    *float64 `json:"to_x"`
					ToY    *float64 `json:"to_y"`
					Steps  int      `json:"steps"`
					Button string   `json:"button"`
					Clicks int      `json:"clicks"`
					DX     int      `json:"dx"`
					DY     int      `json:"dy"`
					Pixels bool     `json:"pixels"`
					Key    string   `json:"key"`
					Mods   []string `json:"mods"`
					Text   string   `json:"text"`
				}
				if err := json.Unmarshal([]byte(raw), &args); err != nil {
					return agent.ToolResult{}, err
				}
				action := strings.ToLower(strings.TrimSpace(args.Action))
				resp := map[string]any{"ok": true, "action": action}
				switch action {
				case "move":
					if args.X == nil || args.Y == nil {
						return agent.ToolResult{}, errors.New("move requires x and y")
					}
					if err := b.Move(*args.X, *args.Y); err != nil {
						return agent.ToolResult{}, err
					}
				case "click":
					if args.X == nil || args.Y == nil {
						return agent.ToolResult{}, errors.New("click requires x and y")
					}
					btn, err := osinput.ParseButton(args.Button)
					if err != nil {
						return agent.ToolResult{}, err
					}
					mods, err := osinput.ParseMods(args.Mods)
					if err != nil {
						return agent.ToolResult{}, err
					}
					if err := b.Click(*args.X, *args.Y, osinput.ClickOptions{Button: btn, Count: args.Clicks, Mods: mods}); err != nil {
						return agent.ToolResult{}, err
					}
				case "drag":
					if args.X == nil || args.Y == nil || args.ToX == nil || args.ToY == nil {
						return agent.ToolResult{}, errors.New("drag requires x, y, to_x, and to_y")
					}
					if err := b.Drag(*args.X, *args.Y, *args.ToX, *args.ToY, args.Steps); err != nil {
						return agent.ToolResult{}, err
					}
				case "scroll":
					if args.X == nil || args.Y == nil {
						return agent.ToolResult{}, errors.New("scroll requires x and y")
					}
					if err := b.Scroll(*args.X, *args.Y, args.DX, args.DY, osinput.ScrollOptions{Pixels: args.Pixels}); err != nil {
						return agent.ToolResult{}, err
					}
				case "key":
					if strings.TrimSpace(args.Key) == "" {
						return agent.ToolResult{}, errors.New("key requires key")
					}
					mods, err := osinput.ParseMods(args.Mods)
					if err != nil {
						return agent.ToolResult{}, err
					}
					if err := b.KeyTap(args.Key, mods); err != nil {
						return agent.ToolResult{}, err
					}
				case "type":
					if args.Text == "" {
						return agent.ToolResult{}, errors.New("type requires text")
					}
					if err := b.Type(args.Text); err != nil {
						return agent.ToolResult{}, err
					}
					resp["length"] = len([]rune(args.Text))
				default:
					return agent.ToolResult{}, fmt.Errorf("unsupported action %q", args.Action)
				}
				out, err := json.Marshal(resp)
				if err != nil {
					return agent.ToolResult{}, err
				}
				return agent.ToolResult{Content: string(out)}, nil
			},
		},
	}
}

func downscaleImage(src image.Image, maxWidth int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxWidth {
		return src
	}
	nh := max(1, (h*maxWidth)/w)
	dst := image.NewRGBA(image.Rect(0, 0, maxWidth, nh))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}
