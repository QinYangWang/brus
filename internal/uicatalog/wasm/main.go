//go:build js

package main

import (
	"log"
	"os"
	"syscall/js"

	"github.com/QinYangWang/brus/internal/uicatalog"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	slug := ""
	if len(os.Args) > 1 {
		slug = os.Args[1]
	}
	slugSig := ui.NewSignal(slug)
	var ctx *ui.Context
	switchFn := js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) == 0 || ctx == nil {
			return false
		}
		next := args[0].String()
		ctx.Post(func() {
			js.Global().Set("__brusEvents", js.Global().Get("Array").New())
			slugSig.Set(next)
		})
		return true
	})
	defer switchFn.Release()
	js.Global().Set("__brusSwitchDemo", switchFn)
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title: "Brus UI Preview", Width: 800, Height: 480,
			Content: ui.View(func() {
				ctx = ui.Current()
				ui.Dynamic(func() {
					s := slugSig.Get()
					js.Global().Set("__brusDemo", s)
					if s == "" {
						uicatalog.NativeIndex()
						return
					}
					if d, ok := uicatalog.BySlug(s); ok {
						uicatalog.Preview(d.Render, d.Wide)
					} else {
						ui.Text("Unknown demo: " + s)
					}
				})
			}),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
