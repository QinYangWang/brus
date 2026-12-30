package field_test

import (
	"testing"
	"time"

	"github.com/QinYangWang/brus/components/field"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestScrollArrowsVisibilityByScrollabilityAndPosition(t *testing.T) {
	scroll := ui.NewScrollState()
	v := ui.NewTester(func() {
		field.ScrollArrows(scroll, 284, "Up arrow", "Down arrow", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for i := 0; i < 3; i++ {
					ui.Box().Style(s.Height(44), s.Width(s.Fill))
				}
			})
		})
	}, 360, 400)
	v.Frame()
	v.Frame()
	if _, ok := v.Find("Up arrow"); ok {
		t.Fatal("non-scrollable list should not show up arrow")
	}
	if _, ok := v.Find("Down arrow"); ok {
		t.Fatal("non-scrollable list should not show down arrow")
	}
}

func TestScrollArrowsAppearTopMiddleBottom(t *testing.T) {
	scroll := ui.NewScrollState()
	v := ui.NewTester(func() {
		field.ScrollArrows(scroll, 284, "Up arrow", "Down arrow", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for i := 0; i < 20; i++ {
					ui.Box().Style(s.Height(44), s.Width(s.Fill))
				}
			})
		})
	}, 360, 400)
	v.Frame()
	v.Frame()
	if scroll.MaxY() <= 0 {
		t.Fatalf("expected overflow content, maxY=%v", scroll.MaxY())
	}
	if _, ok := v.Find("Up arrow"); ok {
		t.Fatal("at top, up arrow should be hidden")
	}
	if _, ok := v.Find("Down arrow"); !ok {
		t.Fatal("at top of scrollable list, down arrow should show")
	}

	if err := v.Click("Down arrow"); err != nil {
		t.Fatal(err)
	}
	v.Advance(500 * time.Millisecond)
	for range 4 {
		v.Frame()
	}
	if scroll.Y() <= 1 || scroll.MaxY()-scroll.Y() <= 1 {
		t.Fatalf("expected middle scroll position after arrow click, y=%v maxY=%v", scroll.Y(), scroll.MaxY())
	}
	if _, ok := v.Find("Up arrow"); !ok {
		t.Fatal("in middle of scroll, up arrow should show")
	}
	if _, ok := v.Find("Down arrow"); !ok {
		t.Fatal("in middle of scroll, down arrow should show")
	}

	scroll.ScrollTo(0, scroll.MaxY())
	for range 4 {
		v.Frame()
	}
	if _, ok := v.Find("Up arrow"); !ok {
		t.Fatal("at bottom, up arrow should show")
	}
	if _, ok := v.Find("Down arrow"); ok {
		t.Fatal("at bottom, down arrow should hide")
	}
}
