package desktop

import (
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestNative(t *testing.T) {
	a := &app{host: "Local", inspect: true}
	v := ui.NewTester(a.view, 1150, 780)
	v.Frame()
	if rect, ok := v.Find("Send"); !ok || rect.Y < 680 || rect.Y > 770 {
		t.Fatalf("composer outside footer: %+v", rect)
	}
	if !v.HasText("Brus") {
		t.Fatal(v.Texts())
	}
	a.snap.Session = durable.Session{ID: "test", Status: "waiting"}
	a.snap.Approval = "task"
	a.snap.Entries = []durable.Entry{{Message: ai.Message{Role: "assistant", Content: "**Hello**"}}}
	a.snap.Partial = "working"
	v.SetDark(true)
	v.Frame()
	if !v.HasText("Approve once") {
		t.Fatal(v.Texts())
	}
}
