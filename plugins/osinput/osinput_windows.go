//go:build windows

package osinput

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

const (
	smCXScreen = 0
	smCYScreen = 1

	inputMouse    = 0
	inputKeyboard = 1

	mouseEventMove       = 0x0001
	mouseEventLeftDown   = 0x0002
	mouseEventLeftUp     = 0x0004
	mouseEventRightDown  = 0x0008
	mouseEventRightUp    = 0x0010
	mouseEventMiddleDown = 0x0020
	mouseEventMiddleUp   = 0x0040
	mouseEventWheel      = 0x0800
	mouseEventHWheel     = 0x1000
	mouseEventAbsolute   = 0x8000

	keyEventKeyUp   = 0x0002
	keyEventUnicode = 0x0004

	wheelDelta = 120
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	procGetCursorPos = user32.NewProc("GetCursorPos")
	procGetSysMetric = user32.NewProc("GetSystemMetrics")
	procSendInput    = user32.NewProc("SendInput")
)

type winPoint struct {
	X int32
	Y int32
}

// winInput matches the 40-byte 64-bit Win32 INPUT structure layout.
type winInput struct {
	Type  uint32
	_     uint32
	Union [32]byte
}

func makeMouseInput(dx, dy int32, mouseData, flags uint32) winInput {
	var in winInput
	in.Type = inputMouse
	binary.LittleEndian.PutUint32(in.Union[0:4], uint32(dx))
	binary.LittleEndian.PutUint32(in.Union[4:8], uint32(dy))
	binary.LittleEndian.PutUint32(in.Union[8:12], mouseData)
	binary.LittleEndian.PutUint32(in.Union[12:16], flags)
	return in
}

func makeKeyInput(vk, scan uint16, flags uint32) winInput {
	var in winInput
	in.Type = inputKeyboard
	binary.LittleEndian.PutUint16(in.Union[0:2], vk)
	binary.LittleEndian.PutUint16(in.Union[2:4], scan)
	binary.LittleEndian.PutUint32(in.Union[4:8], flags)
	return in
}

func sendInputs(inputs []winInput) error {
	if len(inputs) == 0 {
		return nil
	}
	ret, _, err := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	if int(ret) != len(inputs) {
		return fmt.Errorf("osinput: SendInput sent %d/%d events: %w", ret, len(inputs), err)
	}
	return nil
}

func access() bool        { return true }
func requestAccess() bool { return true }

func mainDisplaySize() (float64, float64, error) {
	w, _, _ := procGetSysMetric.Call(smCXScreen)
	h, _, _ := procGetSysMetric.Call(smCYScreen)
	if w == 0 || h == 0 {
		return 0, 0, fmt.Errorf("osinput: GetSystemMetrics returned zero dimensions")
	}
	return float64(w), float64(h), nil
}

func pointerPosition() (float64, float64, error) {
	var pt winPoint
	ret, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if ret == 0 {
		return 0, 0, fmt.Errorf("osinput: GetCursorPos failed: %w", err)
	}
	return float64(pt.X), float64(pt.Y), nil
}

func absCoords(x, y float64) (int32, int32, error) {
	w, h, err := mainDisplaySize()
	if err != nil {
		return 0, 0, err
	}
	nx := int32((x * 65535.0) / max(1, w-1))
	ny := int32((y * 65535.0) / max(1, h-1))
	return max(0, min(65535, nx)), max(0, min(65535, ny)), nil
}

func move(x, y float64) error {
	nx, ny, err := absCoords(x, y)
	if err != nil {
		return err
	}
	return sendInputs([]winInput{makeMouseInput(nx, ny, 0, mouseEventMove|mouseEventAbsolute)})
}

func modVKs(mods Mod) []uint16 {
	var vks []uint16
	if mods&ModCtrl != 0 {
		vks = append(vks, 0x11) // VK_CONTROL
	}
	if mods&ModShift != 0 {
		vks = append(vks, 0x10) // VK_SHIFT
	}
	if mods&ModAlt != 0 {
		vks = append(vks, 0x12) // VK_MENU
	}
	if mods&ModSuper != 0 {
		vks = append(vks, 0x5B) // VK_LWIN
	}
	return vks
}

func mouseFlags(btn Button) (downFlag, upFlag uint32) {
	switch btn {
	case Right:
		return mouseEventRightDown, mouseEventRightUp
	case Middle:
		return mouseEventMiddleDown, mouseEventMiddleUp
	default:
		return mouseEventLeftDown, mouseEventLeftUp
	}
}

func click(x, y float64, btn Button, count int, mods Mod) error {
	if err := move(x, y); err != nil {
		return err
	}
	down, up := mouseFlags(btn)
	vks := modVKs(mods)
	var batch []winInput
	for _, vk := range vks {
		batch = append(batch, makeKeyInput(vk, 0, 0))
	}
	for i := 0; i < count; i++ {
		batch = append(batch, makeMouseInput(0, 0, 0, down), makeMouseInput(0, 0, 0, up))
	}
	for i := len(vks) - 1; i >= 0; i-- {
		batch = append(batch, makeKeyInput(vks[i], 0, keyEventKeyUp))
	}
	return sendInputs(batch)
}

func drag(fromX, fromY, toX, toY float64, steps int) error {
	if err := move(fromX, fromY); err != nil {
		return err
	}
	if err := sendInputs([]winInput{makeMouseInput(0, 0, 0, mouseEventLeftDown)}); err != nil {
		return err
	}
	for _, p := range dragPoints(fromX, fromY, toX, toY, steps) {
		if err := move(p[0], p[1]); err != nil {
			return err
		}
		time.Sleep(8 * time.Millisecond)
	}
	return sendInputs([]winInput{makeMouseInput(0, 0, 0, mouseEventLeftUp)})
}

func scroll(x, y float64, dx, dy int, pixels bool) error {
	if err := move(x, y); err != nil {
		return err
	}
	scale := 1
	if !pixels {
		scale = wheelDelta
	}
	var batch []winInput
	if dy != 0 {
		batch = append(batch, makeMouseInput(0, 0, uint32(int32(dy*scale)), mouseEventWheel))
	}
	if dx != 0 {
		batch = append(batch, makeMouseInput(0, 0, uint32(int32(dx*scale)), mouseEventHWheel))
	}
	return sendInputs(batch)
}

func keyTap(key string, mods Mod) error {
	vk, ok := windowsKeyCodes[key]
	if !ok {
		return fmt.Errorf("%w: unsupported Windows key %q", ErrInvalidKey, key)
	}
	vks := modVKs(mods)
	var batch []winInput
	for _, m := range vks {
		batch = append(batch, makeKeyInput(m, 0, 0))
	}
	batch = append(batch, makeKeyInput(vk, 0, 0), makeKeyInput(vk, 0, keyEventKeyUp))
	for i := len(vks) - 1; i >= 0; i-- {
		batch = append(batch, makeKeyInput(vks[i], 0, keyEventKeyUp))
	}
	return sendInputs(batch)
}

func typeText(text string) error {
	for _, chunk := range chunkUTF16(text, 20) {
		batch := make([]winInput, 0, len(chunk)*2)
		for _, u := range chunk {
			batch = append(batch,
				makeKeyInput(0, u, keyEventUnicode),
				makeKeyInput(0, u, keyEventUnicode|keyEventKeyUp),
			)
		}
		if err := sendInputs(batch); err != nil {
			return err
		}
	}
	return nil
}

// windowsKeyCodes maps canonical key names to Win32 virtual key codes (VK_*).
var windowsKeyCodes = map[string]uint16{
	"a": 0x41, "b": 0x42, "c": 0x43, "d": 0x44, "e": 0x45, "f": 0x46, "g": 0x47,
	"h": 0x48, "i": 0x49, "j": 0x4A, "k": 0x4B, "l": 0x4C, "m": 0x4D, "n": 0x4E,
	"o": 0x4F, "p": 0x50, "q": 0x51, "r": 0x52, "s": 0x53, "t": 0x54, "u": 0x55,
	"v": 0x56, "w": 0x57, "x": 0x58, "y": 0x59, "z": 0x5A,
	"0": 0x30, "1": 0x31, "2": 0x32, "3": 0x33, "4": 0x34,
	"5": 0x35, "6": 0x36, "7": 0x37, "8": 0x38, "9": 0x39,
	"return": 0x0D, "tab": 0x09, "space": 0x20, "backspace": 0x08, "delete": 0x2E, "forwarddelete": 0x2E,
	"escape": 0x1B, "home": 0x24, "end": 0x23, "pageup": 0x21, "pagedown": 0x22,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75,
	"f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
	";": 0xBA, "=": 0xBB, "+": 0xBB, ",": 0xBC, "-": 0xBD, ".": 0xBE, "/": 0xBF,
	"`": 0xC0, "[": 0xDB, "\\": 0xDC, "]": 0xDD, "'": 0xDE,
}
