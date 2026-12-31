package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestComposerBoardUIStatusTabAndAttachmentWiring(t *testing.T) {
	a := runningTestApp()
	a.sideGit = &durable.GitStatus{Branch: "feature/limits-card"}
	a.ctxUsage = durable.ContextUsage{Window: 200_000, System: 20_000, User: 40_000}

	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	a.files = []attachment{{name: "notes.md", body: "hello"}}
	a.images = []imageAttachment{{name: "shot.png", data: buf.Bytes()}}

	v := ui.NewTester(a.view, 1280, 840)
	for range 5 {
		v.Frame()
	}

	if !v.HasText("feature/limits-card") {
		t.Fatalf("status tab missing branch name: %v", v.Texts())
	}
	// 60k / 200k = 30% in the status tab context meter.
	if !v.HasText("30%") {
		t.Fatalf("status tab missing context usage percent: %v", v.Texts())
	}
	if _, ok := v.Find("notes.md"); !ok {
		t.Fatalf("file attachment tile missing: %v", v.Texts())
	}
	prefix := a.tr("removePrefix")
	// Image tiles render as pure thumbnails (BoardUI style): the filename is
	// exposed via tooltip and the dismiss button label, not a text label.
	if _, ok := v.Find(prefix + "shot.png"); !ok {
		t.Fatalf("image attachment tile missing: %v", v.Texts())
	}
	if err := v.Click(prefix + "notes.md"); err != nil {
		t.Fatalf("click remove file: %v", err)
	}
	v.Frame()
	if len(a.files) != 0 || len(a.images) != 1 {
		t.Fatalf("removing file tile should only drop files[0]: files=%d images=%d", len(a.files), len(a.images))
	}
	if err := v.Click(prefix + "shot.png"); err != nil {
		t.Fatalf("click remove image: %v", err)
	}
	v.Frame()
	if len(a.images) != 0 {
		t.Fatalf("removing image tile should drop images[0], got %d", len(a.images))
	}
}

func TestComposerOptionsAttachmentsCarryImageData(t *testing.T) {
	a := runningTestApp()
	a.init()
	a.files = []attachment{{name: "main.go", body: "package main"}}
	a.images = []imageAttachment{{name: "diagram.png", data: []byte("png-bytes")}}
	opts := a.promptOptions()
	if opts.AttachmentsFunc == nil {
		t.Fatal("AttachmentsFunc is nil")
	}
	list := opts.AttachmentsFunc()
	if len(list) != 2 {
		t.Fatalf("expected 2 attachments, got %d", len(list))
	}
	if list[0].Name != "main.go" || list[0].Kind == components.AttachmentImage {
		t.Fatalf("unexpected file attachment: %+v", list[0])
	}
	if list[1].Name != "diagram.png" || list[1].Kind != components.AttachmentImage || string(list[1].Data) != "png-bytes" {
		t.Fatalf("unexpected image attachment: %+v", list[1])
	}
}
