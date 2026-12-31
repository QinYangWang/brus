package components_test

import (
	"math"
	"testing"

	"github.com/QinYangWang/brus/components"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestConversationCenteredEmptyAlignsLeadAndPrompt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paneW float32
	}{
		{"wide-pane", 1100},
		{"narrow-pane-with-sidebars", 630},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const leftW, rightW = 260, 335
			v := ui.NewTester(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Box().Style(s.Width(leftW), s.Height(s.Fill), s.Shrink(0)).Children(func() {})
					ui.Column().Style(s.Width(tc.paneW), s.Height(s.Fill), s.Shrink(0)).Children(func() {
						components.ConversationCenteredEmpty(nil, "", func() bool { return true },
							func() {
								ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(0, 0, 24, 0)).Children(func() {
									ui.Text("lead-marker").Style(s.Width(48)).Children(func() {})
								})
							},
							func(*ui.Signal[float32]) {},
							func() {
								ui.Column().Style(s.Width(s.Fill), s.Height(80)).Label("prompt-card").Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
										ui.Text("prompt-marker").Style(s.FontSize(10)).Children(func() {})
									})
								})
							},
						)
					})
					ui.Box().Style(s.Width(rightW), s.Height(s.Fill), s.Shrink(0)).Children(func() {})
				})
			}, leftW+tc.paneW+rightW, 800)
			for range 3 {
				v.Frame()
			}
			leadRect, okLead := v.Find("lead-marker")
			promptRect, okPrompt := v.Find("prompt-marker")
			if !okLead || !okPrompt {
				t.Fatalf("markers missing: lead=%v prompt=%v", okLead, okPrompt)
			}
			wantCenter := float32(leftW) + tc.paneW/2
			leadCenter := leadRect.X + leadRect.W/2
			promptCenter := promptRect.X + promptRect.W/2
			if math.Abs(float64(leadCenter-wantCenter)) > 2 {
				t.Fatalf("lead center = %.1f, want pane center %.1f", leadCenter, wantCenter)
			}
			if math.Abs(float64(promptCenter-wantCenter)) > 2 {
				t.Fatalf("prompt center = %.1f, want pane center %.1f (lead center %.1f, prompt rect %+v)", promptCenter, wantCenter, leadCenter, promptRect)
			}
			cardRect := promptRect
			for _, info := range v.AccessAll() {
				if info.Name == "prompt-card" {
					cardRect = info.Bounds
					break
				}
			}
			wantLeft := float32(leftW + 28)
			wantRight := float32(leftW) + tc.paneW - 28
			if tc.paneW-2*28 > 760 {
				wantLeft = wantCenter - 380
				wantRight = wantCenter + 380
			}
			if math.Abs(float64(cardRect.X-wantLeft)) > 2 || math.Abs(float64(cardRect.X+cardRect.W-wantRight)) > 2 {
				t.Fatalf("prompt card horizontal bounds = [%.1f, %.1f], want [%.1f, %.1f]", cardRect.X, cardRect.X+cardRect.W, wantLeft, wantRight)
			}
		})
	}
}
