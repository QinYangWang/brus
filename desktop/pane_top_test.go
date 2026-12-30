package desktop

import (
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestRightPanesReachWindowTop(t *testing.T) {
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Title: "Top bar chat", Workspace: "demo", Status: "completed"},
			Entries: []durable.Entry{{Message: ai.NewUserMessage("hello")}},
		},
	}
	v := ui.NewTester(a.view, 1400, 900)
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 72, Bottom: 27})
	v.Frame()

	if err := v.Click(testTr(a, "summary")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	summaryTitle, ok := v.Find(testTr(a, "summary"))
	// The first testTr(a, "summary") label in render order is now the panel header (top bar button is icon-only).
	if !ok || summaryTitle.Y < 0 || summaryTitle.Y > 20 || summaryTitle.X < 1000 {
		t.Fatalf("summary title should sit in the top 40px row of the right pane: %+v ok=%v", summaryTitle, ok)
	}
	img := v.Image()
	divX := 0
	for x := 1055; x < 1070; x++ {
		if img.RGBAAt(x, 450) != img.RGBAAt(x-1, 450) {
			divX = x
			break
		}
	}
	if divX == 0 {
		t.Fatal("summary divider column not found")
	}
	divColor := img.RGBAAt(divX, 450)
	if divColor == img.RGBAAt(divX-2, 450) || img.RGBAAt(divX, 0) != divColor || img.RGBAAt(divX, 899) != divColor {
		t.Fatalf("summary divider must span full height y=0..899: top=%v mid=%v bottom=%v ref=%v", img.RGBAAt(divX, 0), divColor, img.RGBAAt(divX, 899), img.RGBAAt(divX-2, 450))
	}

	if err := v.Click(testTr(a, "rightSidebar")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	paneLeft := int(float32(1400) - min(float32(920), max(float32(620), float32(1400)*0.5)))
	tab, ok := v.Find(testTr(a, "tabNew"))
	if !ok || tab.Y < 4 || tab.Y > 30 || tab.X < float32(paneLeft) || tab.X > float32(paneLeft+60) {
		t.Fatalf("side tab should sit in the top 40px row of the right pane: %+v", tab)
	}
	img = v.Image()
	divX = 0
	for x := paneLeft - 4; x < paneLeft+8; x++ {
		if img.RGBAAt(x, 450) != img.RGBAAt(x-1, 450) {
			divX = x
			break
		}
	}
	if divX == 0 {
		t.Fatal("side divider column not found")
	}
	divColor = img.RGBAAt(divX, 450)
	if img.RGBAAt(divX, 0) != divColor || img.RGBAAt(divX, 899) != divColor {
		t.Fatalf("side panel divider must span full height: top=%v bottom=%v mid=%v", img.RGBAAt(divX, 0), img.RGBAAt(divX, 899), divColor)
	}
}
