package main

import (
	"log"

	"github.com/QinYangWang/brus/internal/uicatalog"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func catalogView() {
	uicatalog.NativeIndex()
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Brus UI Catalog",
			Width:     1120,
			Height:    780,
			MinWidth:  780,
			MinHeight: 560,
			Content:   ui.View(catalogView),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
