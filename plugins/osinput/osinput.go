// Package osinput posts synthetic mouse and keyboard events and reports the
// main display size and pointer location:
//
//	if !osinput.Access() {
//		osinput.RequestAccess()
//	}
//	_ = osinput.Click(420, 300, osinput.ClickOptions{})
//	_ = osinput.KeyTap("CmdOrCtrl+C", 0)
//	_ = osinput.Type("hello")
//
// It uses CoreGraphics on macOS through purego, and SendInput on Windows,
// with zero CGO. Other platforms return errors.ErrUnsupported.
//
// macOS requires Accessibility permission in System Settings
// (Privacy & Security -> Accessibility); see Access and RequestAccess.
// All functions are safe to call from any goroutine and do not require an
// active mygo.App event loop.
package osinput

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unicode/utf16"
)

// Errors returned by osinput.
var (
	// ErrDenied is returned when the system has not granted permission to post
	// synthetic input events (Accessibility access on macOS).
	ErrDenied = errors.New("osinput: accessibility permission denied")
	// ErrInvalidKey is returned when a key name, button, or modifier is unknown.
	ErrInvalidKey = errors.New("osinput: invalid key")
)

// Button identifies a mouse button.
type Button int

const (
	// Left is the primary mouse button.
	Left Button = iota
	// Right is the secondary mouse button.
	Right
	// Middle is the middle mouse button.
	Middle
)

// ParseButton parses a button name ("left", "right", "middle", or empty for Left).
func ParseButton(s string) (Button, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "left":
		return Left, nil
	case "right":
		return Right, nil
	case "middle":
		return Middle, nil
	default:
		return Left, fmt.Errorf("%w: unknown button %q", ErrInvalidKey, s)
	}
}

// Mod is a bitmask of keyboard modifiers.
type Mod uint32

const (
	// ModShift is the Shift modifier.
	ModShift Mod = 1 << iota
	// ModCtrl is the Control modifier.
	ModCtrl
	// ModAlt is the Alt/Option modifier.
	ModAlt
	// ModSuper is the Command (macOS) or Windows/Super modifier.
	ModSuper
)

// ParseMods parses a list of modifier names into a Mod bitmask.
func ParseMods(names []string) (Mod, error) {
	var m Mod
	for _, raw := range names {
		parsed, ok := parseModToken(raw)
		if !ok {
			return 0, fmt.Errorf("%w: unknown modifier %q", ErrInvalidKey, raw)
		}
		m |= parsed
	}
	return m, nil
}

func parseModToken(s string) (Mod, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "shift":
		return ModShift, true
	case "ctrl", "control":
		return ModCtrl, true
	case "alt", "option":
		return ModAlt, true
	case "cmd", "command", "super", "meta", "win":
		return ModSuper, true
	case "cmdorctrl", "commandorcontrol":
		if runtime.GOOS == "darwin" {
			return ModSuper, true
		}
		return ModCtrl, true
	default:
		return 0, false
	}
}

// KeySpec represents a parsed key accelerator.
type KeySpec struct {
	// Key is the canonical non-modifier key name (for example "c", "return", "f5").
	Key string
	// Mods holds the combined modifier flags.
	Mods Mod
}

// ParseKey parses a MyGo-style accelerator string such as "CmdOrCtrl+C",
// "Ctrl+Shift+P", or a single key name such as "Return", "Escape", or "a".
func ParseKey(accel string) (KeySpec, error) {
	trimmed := strings.TrimSpace(accel)
	if trimmed == "" {
		return KeySpec{}, fmt.Errorf("%w: empty key", ErrInvalidKey)
	}
	// Handle literal "+" key (e.g. "+" or "CmdOrCtrl++").
	if trimmed == "+" {
		return KeySpec{Key: "+"}, nil
	}
	parts := strings.Split(trimmed, "+")
	var trailingPlus bool
	if len(parts) >= 2 && parts[len(parts)-1] == "" && parts[len(parts)-2] == "" {
		trailingPlus = true
		parts = parts[:len(parts)-2]
	}
	var spec KeySpec
	for i, p := range parts {
		tok := strings.TrimSpace(p)
		if tok == "" {
			return KeySpec{}, fmt.Errorf("%w: %q", ErrInvalidKey, accel)
		}
		isLast := i == len(parts)-1 && !trailingPlus
		if !isLast {
			mod, ok := parseModToken(tok)
			if !ok {
				return KeySpec{}, fmt.Errorf("%w: unknown modifier %q in %q", ErrInvalidKey, tok, accel)
			}
			spec.Mods |= mod
			continue
		}
		if mod, ok := parseModToken(tok); ok && len(parts) == 1 && !trailingPlus {
			return KeySpec{}, fmt.Errorf("%w: modifier %q requires a key", ErrInvalidKey, tok)
		} else if ok {
			spec.Mods |= mod
			continue
		}
		canon, ok := canonicalKeyName(tok)
		if !ok {
			return KeySpec{}, fmt.Errorf("%w: %q", ErrInvalidKey, tok)
		}
		spec.Key = canon
	}
	if trailingPlus {
		spec.Key = "+"
	}
	if spec.Key == "" {
		return KeySpec{}, fmt.Errorf("%w: missing key in %q", ErrInvalidKey, accel)
	}
	return spec, nil
}

func canonicalKeyName(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", false
	}
	switch s {
	case "return", "enter":
		return "return", true
	case "tab":
		return "tab", true
	case "space", "spacebar":
		return "space", true
	case "backspace":
		return "backspace", true
	case "delete", "del":
		return "delete", true
	case "forwarddelete":
		return "forwarddelete", true
	case "escape", "esc":
		return "escape", true
	case "up", "arrowup":
		return "up", true
	case "down", "arrowdown":
		return "down", true
	case "left", "arrowleft":
		return "left", true
	case "right", "arrowright":
		return "right", true
	case "home":
		return "home", true
	case "end":
		return "end", true
	case "pageup", "pgup":
		return "pageup", true
	case "pagedown", "pgdn":
		return "pagedown", true
	case "plus":
		return "+", true
	case "minus":
		return "-", true
	case "f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12":
		return s, true
	}
	if len(s) == 1 {
		ch := s[0]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			return s, true
		}
		switch ch {
		case '-', '=', '[', ']', '\\', ';', '\'', ',', '.', '/', '`', '+':
			return s, true
		}
	}
	return "", false
}

// ClickOptions configures a mouse click.
type ClickOptions struct {
	// Button selects which mouse button to click (default Left).
	Button Button
	// Count is the number of consecutive clicks (default 1, clamped to [1, 3]).
	Count int
	// Mods holds keyboard modifiers held during the click.
	Mods Mod
}

func (o ClickOptions) count() int {
	if o.Count <= 0 {
		return 1
	}
	if o.Count > 3 {
		return 3
	}
	return o.Count
}

// ScrollOptions configures a scroll wheel event.
type ScrollOptions struct {
	// Pixels switches scroll deltas from line units to pixel units.
	Pixels bool
}

// Access reports whether the process may post synthetic input events.
// Only macOS requires an explicit Accessibility grant.
func Access() bool { return access() }

// RequestAccess prompts the user for input-posting permission when required
// (Accessibility on macOS) and reports whether access is granted.
func RequestAccess() bool { return requestAccess() }

// MainDisplaySize returns the logical size (in screen points) of the main
// display without requiring an active mygo.App run loop.
func MainDisplaySize() (width, height float64, err error) { return mainDisplaySize() }

// PointerPosition returns the current mouse cursor location in logical screen
// coordinates.
func PointerPosition() (x, y float64, err error) { return pointerPosition() }

// Move moves the mouse pointer to logical screen coordinates (x, y).
func Move(x, y float64) error { return move(x, y) }

// Click moves the pointer to (x, y) and performs one to three mouse clicks.
func Click(x, y float64, opts ClickOptions) error {
	return click(x, y, opts.Button, opts.count(), opts.Mods)
}

// Drag presses the left mouse button at (fromX, fromY), moves along an
// interpolated path to (toX, toY), and releases the button.
func Drag(fromX, fromY, toX, toY float64, steps int) error {
	return drag(fromX, fromY, toX, toY, clampDragSteps(steps))
}

// Scroll moves the pointer to (x, y) and posts a scroll wheel event.
// Positive dy scrolls up (or down depending on platform natural scrolling);
// dx scrolls horizontally.
func Scroll(x, y float64, dx, dy int, opts ScrollOptions) error {
	return scroll(x, y, dx, dy, opts.Pixels)
}

// KeyTap presses and releases a key or accelerator with optional extra modifiers.
func KeyTap(key string, mods Mod) error {
	spec, err := ParseKey(key)
	if err != nil {
		return err
	}
	return keyTap(spec.Key, spec.Mods|mods)
}

// Type enters Unicode text using synthetic keyboard events.
func Type(text string) error {
	if text == "" {
		return nil
	}
	return typeText(text)
}

func clampDragSteps(steps int) int {
	if steps <= 0 {
		return 12
	}
	if steps > 100 {
		return 100
	}
	return steps
}

// dragPoints returns interpolated drag coordinates excluding the start point
// and ending exactly at (toX, toY).
func dragPoints(fromX, fromY, toX, toY float64, steps int) [][2]float64 {
	n := clampDragSteps(steps)
	pts := make([][2]float64, n)
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		pts[i-1] = [2]float64{
			fromX + (toX-fromX)*t,
			fromY + (toY-fromY)*t,
		}
	}
	return pts
}

// chunkUTF16 encodes s as UTF-16 and splits it into slices of at most maxUnits
// code units without splitting UTF-16 surrogate pairs across chunks.
func chunkUTF16(s string, maxUnits int) [][]uint16 {
	if s == "" {
		return nil
	}
	if maxUnits < 2 {
		maxUnits = 20
	}
	var chunks [][]uint16
	var cur []uint16
	for _, r := range s {
		encoded := utf16.Encode([]rune{r})
		if len(cur)+len(encoded) > maxUnits && len(cur) > 0 {
			chunks = append(chunks, cur)
			cur = nil
		}
		cur = append(cur, encoded...)
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}
