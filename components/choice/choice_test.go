package choice_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/choice"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestChoicePrimitives(t *testing.T) {
	checked := ui.NewSignal(false)
	tri := ui.NewSignal(ui.CheckMixed)
	sw := ui.NewSignal(false)
	radio := ui.NewSignal("a")
	sl := ui.NewSignal(50.0)
	reacted, added := false, false

	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		ui.Column().Style(s.Padding(16), s.Gap(10)).Children(func() {
			choice.Checkbox(checked, "Agree")
			choice.CheckboxState(tri, "Select all")
			choice.SwitchLabeled(sw, "Alerts")
			choice.RadioGroup(func() {
				choice.RadioItem(radio, "a", "Opt A", "First", choice.RadioProps{Variant: choice.RadioDefault})
				choice.RadioItem(radio, "b", "Opt B", "Second", choice.RadioProps{Variant: choice.RadioRow})
				choice.RadioItem(radio, "c", "Opt C", "Third", choice.RadioProps{Variant: choice.RadioCard})
				choice.RadioItem(radio, "d", "Opt D", "Fourth", choice.RadioProps{Variant: choice.RadioTile})
			})
			choice.Slider(sl, choice.SliderProps{Min: 0, Max: 100, Step: 25, Label: "Volume", ShowStops: true})
			choice.ReactionGroup(func() {
				choice.Reaction("👍", 3, reacted, func() { reacted = !reacted })
			}, func() { added = true })
		})
	}, 600, 620)
	v.Frame()

	for _, lbl := range []string{"Agree", "Select all", "Alerts", "Opt C", "👍", "Add reaction"} {
		if err := v.Click(lbl); err != nil {
			t.Fatal(lbl, err)
		}
		v.Frame()
	}
	if !checked.Peek() || tri.Peek() != ui.CheckOn || !sw.Peek() || radio.Peek() != "c" || !reacted || !added {
		t.Fatalf("unexpected state: checked=%v tri=%v sw=%v radio=%v reacted=%v added=%v",
			checked.Peek(), tri.Peek(), sw.Peek(), radio.Peek(), reacted, added)
	}
}
