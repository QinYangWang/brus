package feedback_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFeedbackPrimitives(t *testing.T) {
	dlg := ui.NewSignal(false)
	drw := ui.NewSignal(false)
	dismissed := false

	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		ui.Column().Style(s.Padding(16), s.Gap(10)).Children(func() {
			feedback.Spinner()
			feedback.Alert(feedback.AlertProps{
				Variant:     feedback.AlertWarning,
				Title:       "Heads up",
				Description: "Check settings.",
				ActionLabel: "Fix",
				OnAction:    func() {},
				OnClose:     func() { dismissed = true },
			})
			feedback.Progress(64, feedback.ProgressProps{Variant: feedback.ProgressBrand, Label: "Uploading", ShowValue: true})
			ui.Button("Open Dialog").OnClick(func() { dlg.Set(true) })
			ui.Button("Open Drawer").OnClick(func() { drw.Set(true) })
			ui.Button("Notify").OnClick(func() {
				feedback.ShowToast(feedback.ToastSuccess, "Saved", "All changes stored", feedback.ToastAction{Label: "Undo"})
			})
		})
		feedback.Dialog(dlg, feedback.DialogProps{Title: "Confirm", BorderedHeader: true, BorderedFooter: true}, func() {
			ui.Text("Are you sure?")
		}, func() {
			ui.Button("Done").OnClick(func() { dlg.Set(false) })
		})
		feedback.Drawer(drw, feedback.DrawerProps{Side: feedback.DrawerRight, Title: "Sheet", ShowClose: true}, func() {
			ui.Text("Sheet body")
		})
		feedback.ToastViewport()
	}, 640, 520)
	v.Frame()

	if err := v.Click("Dismiss alert"); err != nil {
		t.Fatal(err)
	}
	if !dismissed {
		t.Fatal("alert close did not run")
	}
	if err := v.Click("Open Dialog"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("Are you sure?") {
		t.Fatal("dialog did not open")
	}
	if err := v.Click("Done"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Open Drawer"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("Sheet body") {
		t.Fatal("drawer did not open")
	}
	if err := v.Click("Close"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Notify"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("All changes stored") {
		t.Fatalf("toast missing: %v", v.Texts())
	}
}
