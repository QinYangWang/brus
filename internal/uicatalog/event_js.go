//go:build js

package uicatalog

import "syscall/js"

func EmitEvent(name string) {
	arr := js.Global().Get("__brusEvents")
	if arr.IsUndefined() || arr.IsNull() {
		arr = js.Global().Get("Array").New()
		js.Global().Set("__brusEvents", arr)
	}
	arr.Call("push", name)
}
