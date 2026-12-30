package display_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDisplayPrimitives(t *testing.T) {
	colOpen := ui.NewSignal(false)
	a1 := ui.NewSignal(false)
	a2 := ui.NewSignal(false)
	m1 := ui.NewSignal(false)
	m2 := ui.NewSignal(false)

	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		ui.ScrollView().Children(func() {
			ui.Column().Style(s.Padding(16), s.Gap(10)).Children(func() {
				display.Heading("Title", display.HeadingProps{Size: display.Heading4})
				display.BodyText("Body copy", display.BodyTextProps{Size: display.TextBase})
				display.Caption("META", display.CaptionProps{Size: display.CaptionSM, Uppercase: true, Compact: true})
				display.InlineCode("go test", display.InlineCodeProps{Color: display.CodeBrand})
				display.Label("Name", display.LabelProps{Required: true, Hint: "Public"})
				display.AvatarGroup(func() {
					display.Avatar("Ada Lovelace", nil, display.AvatarProps{Size: display.AvatarMD, Outline: true})
					display.Avatar("Grace Hopper", nil, display.AvatarProps{Shape: display.AvatarSquare})
				})
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					display.Badge("Default")
					display.Badge("Brand", display.BadgeProps{Variant: display.BadgeBrand, Ringed: true})
					display.Badge("Success", display.BadgeProps{Variant: display.BadgeSuccess, Shape: display.BadgePill})
					display.StatusBadge("Running", s.Palette.Success)
					display.IconBadge(lucide.Folder, 36)
				})
				display.KbdGroup("⌘", "K")
				display.Collapsible(colOpen, "More", func() { display.Text("Details body") })
				display.Accordion(func(acc *display.AccordionHandle) {
					display.AccordionItem(acc, "Single 1", a1, func() { display.Text("Body S1") })
					display.AccordionItem(acc, "Single 2", a2, func() { display.Text("Body S2") })
				})
				display.Accordion(func(acc *display.AccordionHandle) {
					display.AccordionItem(acc, "Multi 1", m1, func() { display.Text("Body M1") })
					display.AccordionItem(acc, "Multi 2", m2, func() { display.Text("Body M2") })
				}, display.AccordionProps{Multiple: true})
				display.Table(func() {
					display.TableHeader(func() {
						display.TableRow(func() { display.TableHead("Key"); display.TableHead("Val", s.End) })
					})
					display.TableBody(func() {
						display.TableRow(func() {
							display.TableCell(func() { display.Text("A") })
							display.TableCell(func() { display.Text("1") }, s.End)
						})
					})
					display.TableFooter(func() {
						display.TableRow(func() {
							display.TableCell(func() { display.TextMuted("Total") })
							display.TableCell(func() { display.Text("1") }, s.End)
						})
					})
				})
				display.Skeleton(80, 14, display.SkeletonProps{Shape: display.SkeletonText})
			})
		})
	}, 640, 820)
	v.Frame()

	for _, click := range []string{"More", "Single 1", "Single 2", "Multi 1", "Multi 2"} {
		if err := v.Click(click); err != nil {
			t.Fatal(click, err)
		}
		v.Frame()
	}
	if !colOpen.Peek() || a1.Peek() || !a2.Peek() || !m1.Peek() || !m2.Peek() {
		t.Fatalf("unexpected disclosure state: col=%v a1=%v a2=%v m1=%v m2=%v", colOpen.Peek(), a1.Peek(), a2.Peek(), m1.Peek(), m2.Peek())
	}
}
