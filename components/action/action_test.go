package action_test

import (
	"bytes"
	"testing"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSelectedSegmentHasNoHoverBackground(t *testing.T) {
	idx := ui.NewSignal(0)
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		action.SegmentedControl(idx, []string{"First", "Second"}, nil)
	}, 240, 80)
	v.Frame()
	if err := v.Click("Second"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if idx.Peek() != 1 {
		t.Fatal(idx.Peek())
	}
	hovered := v.Image()
	v.MoveTo(ui.Point{X: 225, Y: 70})
	v.Frame()
	if !bytes.Equal(hovered.Pix, v.Image().Pix) {
		t.Fatal("pointer changed selected segment")
	}
	v.Key(0, ui.KeyLeft)
	v.Frame()
	if idx.Peek() != 0 {
		t.Fatal("arrow key did not change segment")
	}
}

func TestButtonsAndCopyButton(t *testing.T) {
	clicked := false
	copied := ""
	v := ui.NewTester(func() {
		theme.Apply(theme.Dark)
		ui.Row().Style(s.Padding(12), s.Gap(6), s.Wrap(true)).Children(func() {
			action.Button("Primary").OnClick(func() { clicked = true })
			action.Button("Secondary", action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD})
			action.Button("Brand", action.ButtonProps{Variant: action.Brand, Pill: true})
			action.Button("Pending", action.ButtonProps{Variant: action.Primary, Pending: true})
			action.IconButton(lucide.Plus, "Add")
			action.CopyButton("hello", action.CopyButtonProps{OnCopy: func(v string) { copied = v }})
		})
	}, 480, 120)
	v.Frame()
	if err := v.Click("Primary"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !clicked || copied != "hello" || !v.HasText("Copied") {
		if !clicked || copied != "hello" {
			t.Fatalf("clicked=%v copied=%q", clicked, copied)
		}
	}
}

func TestIconButtonDefaultsToTransparent(t *testing.T) {
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		ui.Row().Style(s.Padding(12), s.Gap(8), s.Background(s.Palette.Background)).Children(func() {
			action.IconButton(lucide.Search, "Search", action.ButtonProps{Selected: false})
			action.IconButton(lucide.Gear, "Settings", action.ButtonProps{Size: action.SizeIcon})
		})
	}, 160, 64)
	v.Frame()
	bg := v.Image().RGBAAt(2, 2)
	for _, label := range []string{"Search", "Settings"} {
		r, ok := v.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		got := v.Image().RGBAAt(int(r.X+2), int(r.Y+r.H/2))
		if got != bg {
			t.Fatalf("%s button should be transparent at rest: got=%v want=%v", label, got, bg)
		}
	}
}

func TestIconButtonIsSquareForEverySize(t *testing.T) {
	v := ui.NewTester(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			action.IconButton(lucide.Plus, "xs", action.ButtonProps{Size: action.SizeXS})
			action.IconButton(lucide.Plus, "sm", action.ButtonProps{Size: action.SizeSM})
			action.IconButton(lucide.Plus, "md", action.ButtonProps{Size: action.SizeMD})
			action.IconButton(lucide.Plus, "icon", action.ButtonProps{Size: action.SizeIcon})
			action.IconButton(lucide.Plus, "iconsm", action.ButtonProps{Size: action.SizeIconSM})
		})
	}, 320, 80)
	v.Frame()
	for label, want := range map[string]float32{"xs": 20, "sm": 24, "md": 28, "icon": 30, "iconsm": 24} {
		r, ok := v.Find(label)
		if !ok || r.W != want || r.H != want {
			t.Fatalf("IconButton %s rect = %+v (ok=%v), want %gx%g", label, r, ok, want, want)
		}
	}
}
