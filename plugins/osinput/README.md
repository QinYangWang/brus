# osinput

Synthetic mouse and keyboard input, main display dimensions, and pointer
position for [MyGo](https://github.com/egoist/mygo) apps and headless tools:
CoreGraphics through `purego` on macOS and `SendInput` on Windows. It is pure
Go with zero CGO. Other platforms return `errors.ErrUnsupported`.

```go
if !osinput.Access() {
	osinput.RequestAccess()
}
w, h, err := osinput.MainDisplaySize()
err = osinput.Click(w/2, h/2, osinput.ClickOptions{})
err = osinput.KeyTap("CmdOrCtrl+C", 0)
err = osinput.Type("hello")
```

All functions are safe to call from any goroutine and do not require a running
`mygo.App` event loop.

## Permissions

- **macOS**: Requires Accessibility access in System Settings
  (`Privacy & Security -> Accessibility`). Use `Access()` to check and
  `RequestAccess()` to prompt once. Mutating input calls return `ErrDenied`
  when permission is not granted.
- **Windows**: `Access()` and `RequestAccess()` report `true` in normal desktop
  sessions.

## Tests

Unit tests never post real OS events:

```sh
go test ./plugins/osinput
```

Set `MYGO_OSINPUT=1` to run the read-only live display and pointer check:

```sh
MYGO_OSINPUT=1 go test -v ./plugins/osinput -run TestDeviceReadOnly
```
