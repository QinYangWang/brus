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
			Session: durable.Session{ID: "s1", Title: "顶栏会话", Workspace: "demo", Status: "completed"},
			Entries: []durable.Entry{{Message: ai.Message{Role: "user", Content: "你好"}}},
		},
	}
	v := ui.NewTester(a.view, 1400, 900)
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 72, Bottom: 27})
	v.Frame()

	if err := v.Click("摘要"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	summaryTitle, ok := v.Find("摘要")
	// The first "摘要" label in render order is now the panel header (top bar button is icon-only).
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

	if err := v.Click("右侧边栏"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	tab, ok := v.Find("新标签页")
	if !ok || tab.Y < 4 || tab.Y > 30 || tab.X < 840 {
		t.Fatalf("side tab should sit in the top 40px row of the right pane: %+v", tab)
	}
	img = v.Image()
	divX = 0
	for x := 835; x < 850; x++ {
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
