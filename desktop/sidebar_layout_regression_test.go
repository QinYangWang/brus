package desktop

import (
	"fmt"
	"testing"

	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestSidebarSessionLabelWidthAndHoverSqueeze(t *testing.T) {
	a := runningTestApp()
	a.sessions[0].Title = "Short title regression text one two three"
	v := ui.NewTester(a.view, 1240, 820)
	for i := 0; i < 5; i++ {
		v.Frame()
	}
	r1, ok := v.Find("Short title regression text one two three")
	if !ok {
		t.Fatal("session label not found")
	}
	// Previously W was stuck at 126 because 62px right padding was always reserved.
	if r1.W < 160 {
		t.Fatalf("non-hover label width too small (still reserving hover buttons): %+v", r1)
	}
	archLabel := testTr(a, "archive") + " " + a.sessions[0].Title
	if _, found := v.Find(archLabel); found {
		t.Fatal("hover archive button should not be mounted when not hovered")
	}

	if err := v.Hover("Short title regression text one two three"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	rh, _ := v.Find("Short title regression text one two three")
	if rh.W >= r1.W {
		t.Fatalf("hover should squeeze text for trailing buttons: normal=%+v hover=%+v", r1, rh)
	}
	ab, found := v.Find(archLabel)
	if !found {
		t.Fatal("hover archive button missing while hovered")
	}
	for i := 0; i < 8; i++ {
		before := v.Stats()
		a.syncState()
		v.Frame()
		after := v.Stats()
		if made := after.Made - before.Made; made > 0 {
			t.Fatalf("hover frame %d rebuilt %d elements", i, made)
		}
		cur, _ := v.Find(archLabel)
		lbl, _ := v.Find("Short title regression text one two three")
		if cur != ab || lbl != rh {
			t.Fatalf("hover geometry jittered: btn %+v -> %+v, label %+v -> %+v", ab, cur, rh, lbl)
		}
	}

	v.MoveTo(ui.Point{X: 900, Y: 500})
	v.Frame()
	v.Frame()
	r2, _ := v.Find("Short title regression text one two three")
	if r2 != r1 {
		t.Fatalf("label did not expand back after hover left: %+v vs %+v", r2, r1)
	}
}

func TestSidebarBottomRowsReachableAboveSettings(t *testing.T) {
	for _, height := range []float32{820, 600} {
		a := runningTestApp()
		for i := 0; i < 3; i++ {
			a.squad = append(a.squad, SquadMember{ID: fmt.Sprint("m", i), Name: fmt.Sprintf("Member %d", i), Workspace: "brus"})
		}
		for i := 2; i <= 35; i++ {
			a.sessions = append(a.sessions, durable.Session{
				ID: fmt.Sprint("s", i), Workspace: "brus",
				Title: fmt.Sprintf("Session title %d", i), Status: "completed", Model: "m1",
			})
		}
		v := ui.NewTester(a.view, 1240, height)
		for i := 0; i < 5; i++ {
			v.Frame()
		}
		a.sidebarScroll.ScrollTo(0, 1e6)
		for i := 0; i < 12; i++ {
			v.Frame()
			v.Advance(100 * 1000 * 1000)
		}
		a.sidebarScroll.ScrollTo(0, a.sidebarScroll.MaxY())
		for i := 0; i < 4; i++ {
			v.Frame()
		}
		var lastBounds, settingsBounds ui.Rect
		foundLast, foundSettings := false, false
		for _, ai := range v.AccessAll() {
			if ai.Name == "Session title 35" {
				lastBounds, foundLast = ai.Bounds, true
			}
			if ai.Name == testTr(a, "settings") {
				settingsBounds, foundSettings = ai.Bounds, true
			}
		}
		if !foundLast || !foundSettings {
			t.Fatalf("H=%v last=%v settings=%v", height, foundLast, foundSettings)
		}
		if lastBounds.H < 27 || lastBounds.Y+lastBounds.H > settingsBounds.Y {
			t.Fatalf("H=%v last row clipped or covered: last=%+v settings=%+v maxY=%v y=%v", height, lastBounds, settingsBounds, a.sidebarScroll.MaxY(), a.sidebarScroll.Y())
		}
	}
}
