//go:build darwin && !ios

package osinput

import (
	"fmt"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

const (
	cgHIDEventTap = 0

	cgEventLeftMouseDown      = 1
	cgEventLeftMouseUp        = 2
	cgEventRightMouseDown     = 3
	cgEventRightMouseUp       = 4
	cgEventMouseMoved         = 5
	cgEventLeftMouseDragged   = 6
	cgEventScrollWheel        = 22
	cgEventOtherMouseDown     = 25
	cgEventOtherMouseUp       = 26
	cgMouseButtonLeft         = 0
	cgMouseButtonRight        = 1
	cgMouseButtonCenter       = 2
	cgMouseEventClickState    = 1
	cgScrollWheelEventDelta1  = 11
	cgScrollWheelEventDelta2  = 12
	cgScrollWheelEventPt1     = 96
	cgScrollWheelEventPt2     = 97
	cgScrollEventUnitPixel    = 0
	cgScrollEventUnitLine     = 1
	cgEventFlagMaskShift      = 1 << 17
	cgEventFlagMaskControl    = 1 << 18
	cgEventFlagMaskAlternate  = 1 << 19
	cgEventFlagMaskCommand    = 1 << 20
	darwinMaxUnicodeChunkSize = 20
)

type cgPoint struct {
	X float64
	Y float64
}

type cgSize struct {
	Width  float64
	Height float64
}

type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

var (
	cgOnce sync.Once
	cgErr  error

	fnCGPreflightPostEventAccess   func() bool
	fnCGRequestPostEventAccess     func() bool
	fnCGMainDisplayID              func() uint32
	fnCGDisplayBounds              func(uint32) cgRect
	fnCGEventCreate                func(uintptr) uintptr
	fnCGEventGetLocation           func(uintptr) cgPoint
	fnCGEventSetType               func(uintptr, uint32)
	fnCGEventCreateMouseEvent      func(uintptr, uint32, cgPoint, uint32) uintptr
	fnCGEventCreateScrollWheel2    func(uintptr, uint32, uint32, int32, int32, int32) uintptr
	fnCGEventCreateKeyboardEvent   func(uintptr, uint16, bool) uintptr
	fnCGEventKeyboardSetUnicodeStr func(uintptr, uintptr, *uint16)
	fnCGEventSetIntegerValueField  func(uintptr, uint32, int64)
	fnCGEventSetFlags              func(uintptr, uint64)
	fnCGEventPost                  func(uint32, uintptr)
	fnCFRelease                    func(uintptr)
)

func loadCoreGraphics() error {
	cgOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			cgErr = fmt.Errorf("osinput: load CoreGraphics: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			cgErr = fmt.Errorf("osinput: load CoreFoundation: %w", err)
			return
		}
		purego.RegisterLibFunc(&fnCGPreflightPostEventAccess, cg, "CGPreflightPostEventAccess")
		purego.RegisterLibFunc(&fnCGRequestPostEventAccess, cg, "CGRequestPostEventAccess")
		purego.RegisterLibFunc(&fnCGMainDisplayID, cg, "CGMainDisplayID")
		purego.RegisterLibFunc(&fnCGDisplayBounds, cg, "CGDisplayBounds")
		purego.RegisterLibFunc(&fnCGEventCreate, cg, "CGEventCreate")
		purego.RegisterLibFunc(&fnCGEventGetLocation, cg, "CGEventGetLocation")
		purego.RegisterLibFunc(&fnCGEventSetType, cg, "CGEventSetType")
		purego.RegisterLibFunc(&fnCGEventCreateMouseEvent, cg, "CGEventCreateMouseEvent")
		purego.RegisterLibFunc(&fnCGEventCreateKeyboardEvent, cg, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&fnCGEventKeyboardSetUnicodeStr, cg, "CGEventKeyboardSetUnicodeString")
		purego.RegisterLibFunc(&fnCGEventSetIntegerValueField, cg, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&fnCGEventSetFlags, cg, "CGEventSetFlags")
		purego.RegisterLibFunc(&fnCGEventPost, cg, "CGEventPost")
		purego.RegisterLibFunc(&fnCFRelease, cf, "CFRelease")

		// Use the non-variadic ScrollWheelEvent2 (macOS 10.13+) to avoid the
		// arm64 variadic ABI mismatch under purego.
		if sym, err := purego.Dlsym(cg, "CGEventCreateScrollWheelEvent2"); err == nil && sym != 0 {
			purego.RegisterFunc(&fnCGEventCreateScrollWheel2, sym)
		}
	})
	return cgErr
}

func access() bool {
	if err := loadCoreGraphics(); err != nil {
		return false
	}
	return fnCGPreflightPostEventAccess()
}

func requestAccess() bool {
	if err := loadCoreGraphics(); err != nil {
		return false
	}
	return fnCGRequestPostEventAccess()
}

func ensureAccess() error {
	if err := loadCoreGraphics(); err != nil {
		return err
	}
	if !fnCGPreflightPostEventAccess() {
		return ErrDenied
	}
	return nil
}

func mainDisplaySize() (float64, float64, error) {
	if err := loadCoreGraphics(); err != nil {
		return 0, 0, err
	}
	r := fnCGDisplayBounds(fnCGMainDisplayID())
	return r.Size.Width, r.Size.Height, nil
}

func pointerPosition() (float64, float64, error) {
	if err := loadCoreGraphics(); err != nil {
		return 0, 0, err
	}
	ev := fnCGEventCreate(0)
	if ev == 0 {
		return 0, 0, fmt.Errorf("osinput: CGEventCreate failed")
	}
	defer fnCFRelease(ev)
	pt := fnCGEventGetLocation(ev)
	return pt.X, pt.Y, nil
}

func cgFlags(mods Mod) uint64 {
	var flags uint64
	if mods&ModShift != 0 {
		flags |= cgEventFlagMaskShift
	}
	if mods&ModCtrl != 0 {
		flags |= cgEventFlagMaskControl
	}
	if mods&ModAlt != 0 {
		flags |= cgEventFlagMaskAlternate
	}
	if mods&ModSuper != 0 {
		flags |= cgEventFlagMaskCommand
	}
	return flags
}

func mouseTypes(btn Button) (downType, upType, cgBtn uint32) {
	switch btn {
	case Right:
		return cgEventRightMouseDown, cgEventRightMouseUp, cgMouseButtonRight
	case Middle:
		return cgEventOtherMouseDown, cgEventOtherMouseUp, cgMouseButtonCenter
	default:
		return cgEventLeftMouseDown, cgEventLeftMouseUp, cgMouseButtonLeft
	}
}

func postMouse(typ uint32, pt cgPoint, btn uint32, clickState int64, mods Mod) {
	ev := fnCGEventCreateMouseEvent(0, typ, pt, btn)
	if ev == 0 {
		return
	}
	defer fnCFRelease(ev)
	if clickState > 0 {
		fnCGEventSetIntegerValueField(ev, cgMouseEventClickState, clickState)
	}
	if mods != 0 {
		fnCGEventSetFlags(ev, cgFlags(mods))
	}
	fnCGEventPost(cgHIDEventTap, ev)
}

func move(x, y float64) error {
	if err := ensureAccess(); err != nil {
		return err
	}
	postMouse(cgEventMouseMoved, cgPoint{X: x, Y: y}, cgMouseButtonLeft, 0, 0)
	return nil
}

func click(x, y float64, btn Button, count int, mods Mod) error {
	if err := ensureAccess(); err != nil {
		return err
	}
	pt := cgPoint{X: x, Y: y}
	downType, upType, cgBtn := mouseTypes(btn)
	postMouse(cgEventMouseMoved, pt, cgMouseButtonLeft, 0, mods)
	for i := 1; i <= count; i++ {
		postMouse(downType, pt, cgBtn, int64(i), mods)
		postMouse(upType, pt, cgBtn, int64(i), mods)
		if i < count {
			time.Sleep(15 * time.Millisecond)
		}
	}
	return nil
}

func drag(fromX, fromY, toX, toY float64, steps int) error {
	if err := ensureAccess(); err != nil {
		return err
	}
	start := cgPoint{X: fromX, Y: fromY}
	postMouse(cgEventMouseMoved, start, cgMouseButtonLeft, 0, 0)
	postMouse(cgEventLeftMouseDown, start, cgMouseButtonLeft, 1, 0)
	for _, p := range dragPoints(fromX, fromY, toX, toY, steps) {
		postMouse(cgEventLeftMouseDragged, cgPoint{X: p[0], Y: p[1]}, cgMouseButtonLeft, 1, 0)
		time.Sleep(8 * time.Millisecond)
	}
	postMouse(cgEventLeftMouseUp, cgPoint{X: toX, Y: toY}, cgMouseButtonLeft, 1, 0)
	return nil
}

func scroll(x, y float64, dx, dy int, pixels bool) error {
	if err := ensureAccess(); err != nil {
		return err
	}
	postMouse(cgEventMouseMoved, cgPoint{X: x, Y: y}, cgMouseButtonLeft, 0, 0)
	units := uint32(cgScrollEventUnitLine)
	if pixels {
		units = cgScrollEventUnitPixel
	}
	var ev uintptr
	if fnCGEventCreateScrollWheel2 != nil {
		ev = fnCGEventCreateScrollWheel2(0, units, 2, int32(dy), int32(dx), 0)
	} else {
		ev = fnCGEventCreate(0)
		if ev != 0 {
			fnCGEventSetType(ev, cgEventScrollWheel)
			fnCGEventSetIntegerValueField(ev, cgScrollWheelEventDelta1, int64(dy))
			fnCGEventSetIntegerValueField(ev, cgScrollWheelEventDelta2, int64(dx))
			if pixels {
				fnCGEventSetIntegerValueField(ev, cgScrollWheelEventPt1, int64(dy))
				fnCGEventSetIntegerValueField(ev, cgScrollWheelEventPt2, int64(dx))
			}
		}
	}
	if ev == 0 {
		return fmt.Errorf("osinput: create scroll event failed")
	}
	defer fnCFRelease(ev)
	fnCGEventPost(cgHIDEventTap, ev)
	return nil
}

func keyTap(key string, mods Mod) error {
	code, ok := darwinKeyCode(key)
	if !ok {
		return fmt.Errorf("%w: unsupported macOS key %q", ErrInvalidKey, key)
	}
	if err := ensureAccess(); err != nil {
		return err
	}
	flags := cgFlags(mods)
	down := fnCGEventCreateKeyboardEvent(0, code, true)
	if down != 0 {
		if flags != 0 {
			fnCGEventSetFlags(down, flags)
		}
		fnCGEventPost(cgHIDEventTap, down)
		fnCFRelease(down)
	}
	up := fnCGEventCreateKeyboardEvent(0, code, false)
	if up != 0 {
		if flags != 0 {
			fnCGEventSetFlags(up, flags)
		}
		fnCGEventPost(cgHIDEventTap, up)
		fnCFRelease(up)
	}
	return nil
}

func typeText(text string) error {
	if err := ensureAccess(); err != nil {
		return err
	}
	for _, chunk := range chunkUTF16(text, darwinMaxUnicodeChunkSize) {
		down := fnCGEventCreateKeyboardEvent(0, 0, true)
		if down != 0 {
			fnCGEventKeyboardSetUnicodeStr(down, uintptr(len(chunk)), &chunk[0])
			fnCGEventPost(cgHIDEventTap, down)
			fnCFRelease(down)
		}
		up := fnCGEventCreateKeyboardEvent(0, 0, false)
		if up != 0 {
			fnCGEventKeyboardSetUnicodeStr(up, uintptr(len(chunk)), &chunk[0])
			fnCGEventPost(cgHIDEventTap, up)
			fnCFRelease(up)
		}
		time.Sleep(4 * time.Millisecond)
	}
	return nil
}

// darwinKeyCodes maps canonical key names to macOS ANSI virtual key codes (kVK_*).
var darwinKeyCodes = map[string]uint16{
	"a": 0x00, "s": 0x01, "d": 0x02, "f": 0x03, "h": 0x04, "g": 0x05, "z": 0x06, "x": 0x07,
	"c": 0x08, "v": 0x09, "b": 0x0B, "q": 0x0C, "w": 0x0D, "e": 0x0E, "r": 0x0F,
	"y": 0x10, "t": 0x11, "1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15, "6": 0x16, "5": 0x17,
	"=": 0x18, "+": 0x18, "9": 0x19, "7": 0x1A, "-": 0x1B, "8": 0x1C, "0": 0x1D,
	"]": 0x1E, "o": 0x1F, "u": 0x20, "[": 0x21, "i": 0x22, "p": 0x23,
	"return": 0x24, "l": 0x25, "j": 0x26, "'": 0x27, "k": 0x28, ";": 0x29,
	"\\": 0x2A, ",": 0x2B, "/": 0x2C, "n": 0x2D, "m": 0x2E, ".": 0x2F,
	"tab": 0x30, "space": 0x31, "`": 0x32, "backspace": 0x33, "delete": 0x33,
	"escape": 0x35,
	"f1":     0x7A, "f2": 0x78, "f3": 0x63, "f4": 0x76, "f5": 0x60, "f6": 0x61,
	"f7": 0x62, "f8": 0x64, "f9": 0x65, "f10": 0x6D, "f11": 0x67, "f12": 0x6F,
	"home": 0x73, "pageup": 0x74, "forwarddelete": 0x75, "end": 0x77, "pagedown": 0x79,
	"left": 0x7B, "right": 0x7C, "down": 0x7D, "up": 0x7E,
}

func darwinKeyCode(key string) (uint16, bool) {
	c, ok := darwinKeyCodes[key]
	return c, ok
}
