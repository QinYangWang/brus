package desktop

import (
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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

func TestReview(t *testing.T) {
	a := &app{host: "Test", inspect: true, panel: 1, diff: &editor.DiffState{Old: editor.NewBuffer("before"), New: editor.NewBuffer("after"), Layout: editor.DiffUnified}}
	a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
	a.snap = durable.Snapshot{Session: durable.Session{ID: "id", Title: "Edit", Status: "waiting"}, Change: &durable.Change{Path: "file.go", Task: "task"}, Approval: "task", Tasks: []durable.Task{{Kind: "tool", State: "waiting"}}}
	v := ui.NewTester(a.view, 1150, 780)
	v.Frame()
	for _, label := range []string{"Approve once", "Tasks", "file.go"} {
		if !v.HasText(label) {
			t.Fatal(label, v.Texts())
		}
	}
	a.panel = 2
	a.theme = 2
	v.Frame()
	if !v.HasText("Reject") {
		t.Fatal(v.Texts())
	}
}
