package components

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestPromptPasteImageAndText(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	pngBytes := buf.Bytes()
	draft := ui.NewSignal("")
	var pasted [][]byte
	v := ui.NewTester(func() {
		PromptInput(draft, PromptOptions{
			Label:  "msg",
			Submit: func(string) {},
			OnImagePaste: func(b []byte) bool {
				pasted = append(pasted, append([]byte(nil), b...))
				return true
			},
		})
	}, 640, 320)
	for i := 0; i < 4; i++ {
		v.Frame()
	}
	if err := v.Focus("msg"); err != nil {
		t.Fatal(err)
	}
	v.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngBytes))))
	if !v.Command("paste") {
		t.Fatal("paste command not handled")
	}
	v.Frame()
	if len(pasted) != 1 || !bytes.Equal(pasted[0], pngBytes) {
		t.Fatalf("image paste not delivered: %d", len(pasted))
	}
	if draft.Peek() != "" {
		t.Fatalf("image paste inserted text into draft: %q", draft.Peek())
	}

	v.SetClipboard("plain text")
	v.Command("paste")
	v.Frame()
	if draft.Peek() != "plain text" {
		t.Fatalf("text paste broken: %q", draft.Peek())
	}
}
