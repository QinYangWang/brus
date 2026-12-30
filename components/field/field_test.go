package field_test

import (
	"fmt"
	"testing"

	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSelectNavigationAndPlacement(t *testing.T) {
	options := []string{"Short", "An option wider than its trigger"}
	for i := range 30 {
		options = append(options, fmt.Sprintf("Model %02d", i))
	}
	index := ui.NewSignal(0)
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Padding(16, 30)).Children(func() {
			field.SelectIndex("Model", index, options, 140)
		})
	}, 420, 440)
	v.Frame()
	open := func() {
		t.Helper()
		if err := v.Click("Model"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	open()
	trigger, ok := v.Find("Model")
	row, found := v.Find(options[1])
	if !ok || !found || row.W <= trigger.W || row.X+row.W > trigger.X+trigger.W+1 || row.X+row.W < trigger.X+trigger.W-10 {
		t.Fatal(trigger, row)
	}
	v.Key(0, ui.KeyDown)
	if !v.Focused(options[1]) {
		t.Fatal("arrow did not focus next option")
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if index.Peek() != 0 || v.HasText(options[1]) {
		t.Fatal("Escape did not dismiss without changing the selection")
	}
	open()
	v.Key(0, ui.KeyEnd)
	v.Frame()
	last, ok := v.Find(options[len(options)-1])
	if !ok || last.Y < 0 || last.Y+last.H > 440 {
		t.Fatal("last option outside viewport", last)
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if index.Peek() != len(options)-1 || !v.HasText(options[len(options)-1]) {
		t.Fatal(index.Peek(), v.Texts())
	}
}

func TestSelectSeparatesHoveredAndSelectedRows(t *testing.T) {
	options := []string{"Above", "Selected", "Below"}
	index := ui.NewSignal(1)
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		field.SelectIndex("Choice", index, options, 140)
	}, 320, 240)
	v.Frame()
	if err := v.Click("Choice"); err != nil {
		t.Fatal(err)
	}
	v.Frame()

	rowBg := func(name string) any {
		t.Helper()
		r, ok := v.Find(name)
		if !ok {
			t.Fatalf("missing row %q", name)
		}
		return v.Image().At(int(r.X+4), int(r.Y+r.H/2))
	}

	above, ok1 := v.Find("Above")
	selected, ok2 := v.Find("Selected")
	below, ok3 := v.Find("Below")
	if !ok1 || !ok2 || !ok3 {
		t.Fatal(above, selected, below)
	}
	if got := selected.Y - above.Y - above.H; got != field.SelectOptionGap {
		t.Fatalf("gap above = %v, want %v", got, field.SelectOptionGap)
	}
	if got := below.Y - selected.Y - selected.H; got != field.SelectOptionGap {
		t.Fatalf("gap below = %v, want %v", got, field.SelectOptionGap)
	}
	if !v.Focused("Selected") {
		t.Fatal("opened select should focus Selected")
	}
	bgPlain := rowBg("Above")
	bgHighlight := rowBg("Selected")
	if bgHighlight == bgPlain || rowBg("Below") != bgPlain {
		t.Fatalf("initial backgrounds: above=%v selected=%v below=%v", bgPlain, bgHighlight, rowBg("Below"))
	}

	if err := v.Hover("Above"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if index.Peek() != 1 || !v.Focused("Above") || v.Focused("Selected") {
		t.Fatalf("hover Above: index=%d focusedAbove=%v focusedSelected=%v", index.Peek(), v.Focused("Above"), v.Focused("Selected"))
	}
	if rowBg("Above") != bgHighlight || rowBg("Selected") != bgPlain || rowBg("Below") != bgPlain {
		t.Fatalf("hover Above backgrounds: above=%v selected=%v below=%v", rowBg("Above"), rowBg("Selected"), rowBg("Below"))
	}

	if err := v.Hover("Below"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if index.Peek() != 1 || !v.Focused("Below") || v.Focused("Selected") {
		t.Fatalf("hover Below: index=%d focusedBelow=%v focusedSelected=%v", index.Peek(), v.Focused("Below"), v.Focused("Selected"))
	}
	if rowBg("Below") != bgHighlight || rowBg("Selected") != bgPlain || rowBg("Above") != bgPlain {
		t.Fatalf("hover Below backgrounds: above=%v selected=%v below=%v", rowBg("Above"), rowBg("Selected"), rowBg("Below"))
	}

	v.Key(0, ui.KeyUp)
	v.Frame()
	if !v.Focused("Selected") || rowBg("Selected") != bgHighlight || rowBg("Below") != bgPlain {
		t.Fatalf("KeyUp from Below: focusedSelected=%v selected=%v below=%v", v.Focused("Selected"), rowBg("Selected"), rowBg("Below"))
	}
}

func TestInputsAndRichSelect(t *testing.T) {
	text := ui.NewSignal("")
	otp := ui.NewSignal("12")
	rich := ui.NewSignal("one")
	v := ui.NewTester(func() {
		theme.Apply(theme.Dark)
		ui.Column().Style(s.Padding(16), s.Gap(10)).Children(func() {
			field.Input(text, "Name", field.InputProps{Placeholder: "Acme"})
			field.PasswordInput(text, "Secret", field.InputProps{Invalid: true})
			field.SearchInput(text, "Find", field.InputProps{Size: field.InputMD})
			field.AffixInput(text, "Host", func() { ui.Text("https://") }, func() { ui.Text(".dev") })
			field.InputOTP(otp, field.InputOTPProps{Length: 4})
			field.Textarea(text, "Bio", field.TextareaProps{Variant: field.InputGhost, MinLines: 2, MaxLines: 4})
			field.SelectRich("Plan", rich, []field.SelectOption{
				{Value: "one", Label: "Starter", Group: "Tier", Description: "Free"},
				{Value: "two", Label: "Pro", Group: "Tier", Description: "Team"},
				{Value: "del", Label: "Delete", Danger: true},
			}, field.SelectProps{Size: field.InputLG, Width: 200})
		})
	}, 480, 560)
	v.Frame()
	if err := v.Click("Plan"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Pro"); err != nil {
		t.Fatal(err)
	}
	if rich.Peek() != "two" {
		t.Fatalf("rich select got %q, want two", rich.Peek())
	}
}
