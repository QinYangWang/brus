package components_test

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/components"
	"github.com/egoist/mygo/ui"
)

func tinyTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func accessButtonByName(infos []ui.AccessInfo, name string) (ui.AccessInfo, bool) {
	for _, info := range infos {
		if info.Name == name && info.Role == ui.RoleButton {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestPromptBoardUIStatusTabAndContextMeter(t *testing.T) {
	st := &components.PromptState{}
	v := ui.NewTester(func() {
		components.PromptInput(ui.NewSignal(""), components.PromptOptions{
			Label: "Message", Placeholder: "Ask…",
			State: st, Branch: "main", Project: "boardui",
			Context: &components.ContextMeterProps{
				Data: components.ContextBreakdown{Window: 1_000_000, User: 570_000},
				Labels: components.ContextMeterLabels{
					Trigger: "Context usage", WindowTitle: "Context window", Compact: "Compact context",
				},
				OnCompact: func() {},
			},
		})
	}, 760, 560)
	for range 3 {
		v.Frame()
	}

	branchRect, okBranch := v.Find("main")
	projRect, okProj := v.Find("boardui")
	inputRect, okInput := v.Find("Message")
	ctxInfo, okCtx := accessButtonByName(v.AccessAll(), "Context usage")
	if !okBranch || !okProj || !okInput || !okCtx {
		t.Fatalf("status tab pieces missing: branch=%v proj=%v input=%v ctx=%v", okBranch, okProj, okInput, okCtx)
	}
	if branchRect.Y >= inputRect.Y || projRect.Y >= inputRect.Y || ctxInfo.Bounds.Y >= inputRect.Y {
		t.Fatalf("status tab items must sit above composer input: branch=%v proj=%v ctx=%v input=%v", branchRect, projRect, ctxInfo.Bounds, inputRect)
	}
	if !v.HasText("57%") {
		t.Fatalf("context pill percentage missing on status tab: %v", v.Texts())
	}

	if err := v.Click("Context usage"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !st.ContextOpen.Peek() || !v.HasText("Context window") {
		t.Fatalf("context pill click did not open limits card: open=%v texts=%v", st.ContextOpen.Peek(), v.Texts())
	}
}

func TestPromptAttachmentTilesKindsAndRemove(t *testing.T) {
	pngData := tinyTestPNG(t)
	removed := -1
	items := []components.PromptAttachment{
		{Name: "main.go"},
		{Name: "budget.xlsx"},
		{Name: "notes.pdf"},
		{Name: "cat.png", Kind: components.AttachmentImage, Data: pngData},
	}
	v := ui.NewTester(func() {
		components.PromptInput(ui.NewSignal(""), components.PromptOptions{
			Label: "Message",
			AttachmentsFunc: func() []components.PromptAttachment {
				return items
			},
			Remove: func(i int) { removed = i },
		})
	}, 760, 480)
	for range 3 {
		v.Frame()
	}
	for _, name := range []string{"main.go", "budget.xlsx", "notes.pdf"} {
		if _, ok := v.Find(name); !ok {
			t.Fatalf("tile filename %q missing: %v", name, v.Texts())
		}
	}
	closeRect, ok := v.Find("Remove cat.png")
	if !ok {
		t.Fatalf("image tile close button missing: %v", v.Texts())
	}
	if closeRect.W < 15 || closeRect.W > 17 || closeRect.H < 15 || closeRect.H > 17 {
		t.Fatalf("close badge should be 16x16, got %v", closeRect)
	}

	if err := v.Click("Remove budget.xlsx"); err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("expected Remove(1) for budget.xlsx, got %d", removed)
	}
}

func TestPromptAttachmentLandingRingSequence(t *testing.T) {
	st := &components.PromptState{}
	items := ui.NewSignalFunc([]components.PromptAttachment{}, func(a, b []components.PromptAttachment) bool {
		return slices.EqualFunc(a, b, func(x, y components.PromptAttachment) bool { return x.Name == y.Name && x.Kind == y.Kind })
	})
	v := ui.NewTester(func() {
		components.PromptInput(ui.NewSignal(""), components.PromptOptions{
			Label: "Message", State: st,
			AttachmentsFunc: items.Get,
			Remove:          func(int) {},
		})
	}, 760, 480)
	v.Frame()
	hasPercentText := func() bool {
		for _, txt := range v.Texts() {
			if strings.HasSuffix(txt, "%") {
				return true
			}
		}
		return false
	}
	if v.HasText("a.go") {
		t.Fatal("tile should not exist before attach")
	}

	items.Set([]components.PromptAttachment{{Name: "a.go"}, {Name: "b.go"}})
	v.Frame()
	v.Frame()
	if !v.HasText("a.go") || !v.HasText("b.go") {
		t.Fatalf("newly attached tiles missing: %v", v.Texts())
	}
	if _, ok := v.Find("Remove a.go"); ok {
		t.Fatalf("dismiss should wait until landing completes: %v", v.Texts())
	}

	v.Advance(350 * time.Millisecond)
	v.Frame()
	if !hasPercentText() {
		t.Fatalf("expected 9px upload percentage while ring is drawing: %v", v.Texts())
	}

	v.Advance(3 * time.Second)
	v.Frame()
	v.Frame()
	if _, ok := v.Find("Remove a.go"); !ok {
		t.Fatalf("dismiss did not appear after landing: %v", v.Texts())
	}
	if _, ok := v.Find("Remove b.go"); !ok {
		t.Fatalf("second tile did not land sequentially: %v", v.Texts())
	}
	if hasPercentText() {
		t.Fatalf("upload percentage should clear once landed: %v", v.Texts())
	}
}
