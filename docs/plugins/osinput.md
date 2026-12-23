# osinput

`plugins/osinput` posts synthetic mouse and keyboard events and reports the main display logical dimensions and cursor location. It is pure Go with zero CGO and is designed to pair cleanly with MyGo's [`plugins/screencapture`](https://github.com/egoist/mygo/tree/main/plugins/screencapture) package.

- **macOS (`darwin && !ios`)**: CoreGraphics and CoreFoundation loaded lazily via `github.com/ebitengine/purego`.
- **Windows (`windows`)**: `user32.dll` (`SendInput`, `GetCursorPos`, `GetSystemMetrics`).
- **Other platforms**: `Access()` and `RequestAccess()` return `false`; all other calls return `errors.ErrUnsupported`.

The package has no imports of `brus` or `mygo/internal/*`, is safe to call from any goroutine, and does not require a running `mygo.App` event loop (it avoids `mygo.Screen.Displays()`, which dispatches to the main thread).

## Usage

```go
if !osinput.Access() {
    osinput.RequestAccess()
}
w, h, err := osinput.MainDisplaySize()
x, y, err := osinput.PointerPosition()
err = osinput.Move(w/2, h/2)
err = osinput.Click(w/2, h/2, osinput.ClickOptions{Button: osinput.Left, Count: 1})
err = osinput.Drag(100, 100, 300, 200, 12)
err = osinput.Scroll(w/2, h/2, 0, -5, osinput.ScrollOptions{})
err = osinput.KeyTap("CmdOrCtrl+C", 0)
err = osinput.Type("hello world")
```

## API Summary

- **Permissions**: `Access() bool`, `RequestAccess() bool`, `ErrDenied`.
- **Display & pointer**: `MainDisplaySize() (width, height float64, err error)`, `PointerPosition() (x, y float64, err error)`.
- **Mouse**: `Move`, `Click` (`ClickOptions{Button, Count, Mods}`), `Drag` (interpolated, default 12 steps clamped `[1, 100]`), `Scroll` (`ScrollOptions{Pixels}`).
- **Keyboard**: `KeyTap(key, mods)` (supports MyGo-style accelerator syntax including `CmdOrCtrl`), `Type(text)` (UTF-16 chunked in slices of at most 20 code units without splitting surrogate pairs).
- **Parsers**: `ParseButton`, `ParseMods`, `ParseKey`, `ErrInvalidKey`.

## Platform Notes

### macOS
- Requires **Accessibility** permission in **System Settings → Privacy & Security → Accessibility**. Mutating calls check `CGPreflightPostEventAccess()` and return `ErrDenied` when denied.
- Uses the non-variadic `CGEventCreateScrollWheelEvent2` (macOS 10.13+) to avoid the Apple Silicon arm64 variadic ABI mismatch under `purego`, falling back to `CGEventCreate` + `CGEventSetType` + `CGEventSetIntegerValueField` if unavailable.
- Never registers per-call `purego` callbacks.

### Windows
- Uses a 40-byte 64-bit `INPUT` struct layout matching Win32 `SendInput`.
- Scales absolute pointer coordinates to `[0, 65535]`.
- Uses `KEYEVENTF_UNICODE` for arbitrary Unicode input in `Type`.

## Testing

Unit tests run completely offline and never post real input events:

```sh
go test ./plugins/osinput
```

To run the read-only live display and pointer check:

```sh
MYGO_OSINPUT=1 go test -v ./plugins/osinput -run TestDeviceReadOnly
```
