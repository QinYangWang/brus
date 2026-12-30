package desktop

import (
	"testing"

	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestPromptUnifiedLayoutAndExistingSessionSwitch(t *testing.T) {
	a := &app{
		host: "Local",
		info: durable.Info{Workspaces: []string{"demo"}, Models: []string{"m1", "m2"}},
		sessions: []durable.Session{
			{ID: "s1", Title: "Existing chat", Workspace: "demo", Model: "m1", Effort: "low", Mode: "ask", Status: "completed"},
		},
	}
	// Fresh conversation after clicking testTr(a, "newChat").
	a.chosen = true
	v := ui.NewTester(a.view, 1100, 760)
	v.Frame()
	irNew, ok1 := v.Find(testTr(a, "msgLabel"))
	brNew, ok2 := v.Find(testTr(a, "send"))
	if !ok1 || !ok2 {
		t.Fatalf("fresh prompt missing controls: %v", v.Texts())
	}

	// Existing session: model & effort selectors are present and interactive.
	a.snap.Session = a.sessions[0]
	a.chosen = true
	a.model = 0
	a.effort = 1
	a.mode = modeAsk
	v.Frame()
	irOld, _ := v.Find(testTr(a, "msgLabel"))
	brOld, _ := v.Find(testTr(a, "send"))
	if irOld.H != irNew.H || brOld.W != brNew.W {
		t.Fatalf("composer dimensions differ: fresh=(%v,%v) existing=(%v,%v)", irNew, brNew, irOld, brOld)
	}
	// Open model menu and switch to m2 with High effort via the flyout.
	if err := v.Click(testTr(a, "pickerTriggerLabel")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click(testTr(a, "pickerEffortTitle")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("High"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click(testTr(a, "pickerTriggerLabel")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("m2"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.model != 1 || a.effort != 3 {
		t.Fatalf("selector state = model:%d effort:%d, want 1,3", a.model, a.effort)
	}
}

func TestProfileWithoutEffort(t *testing.T) {
	a := app{info: durable.Info{Models: []string{"direct", "gateway"}, ModelsWithoutEffort: []string{"direct"}}, effort: 3}
	if p := a.submissionProfile(); p.Model != "direct" || p.Effort != "" || p.Mode != "trust" {
		t.Fatal(p)
	}
	a.model = 1
	if p := a.submissionProfile(); p.Model != "gateway" || p.Effort != "high" || p.Mode != "trust" {
		t.Fatal(p)
	}
}
