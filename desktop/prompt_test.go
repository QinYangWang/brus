package desktop

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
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

func TestPromptContextMenusInStatusTab(t *testing.T) {
	a := &app{
		host:   "Local-Desk",
		chosen: true,
		lang:   1,
		targets: []Target{
			{Name: "Local-Desk"},
			{Name: "Build-Box"},
		},
		info: durable.Info{Workspaces: []string{"alpha", "beta"}, Models: []string{"m1"}},
	}
	v := ui.NewTester(a.view, 1200, 800)
	for range 3 {
		v.Frame()
	}

	findMenuBtn := func(name string) (ui.AccessInfo, bool) {
		for _, info := range v.AccessAll() {
			if info.Role == ui.RoleMenuButton && info.Name == name {
				return info, true
			}
		}
		return ui.AccessInfo{}, false
	}
	clickInfo := func(info ui.AccessInfo) {
		v.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		v.Frame()
	}

	hostBtn, okHost := findMenuBtn("Local-Desk")
	projBtn, okProj := findMenuBtn("alpha")
	inputRect, okInput := v.Find(testTr(a, "msgLabel"))
	sendRect, okSend := v.Find(testTr(a, "send"))
	if !okHost || !okProj || !okInput || !okSend {
		t.Fatalf("missing prompt context controls: host=%v proj=%v input=%v send=%v", okHost, okProj, okInput, okSend)
	}
	// BoardUI ComposerPanel status tab: project/host selectors live in the grey
	// tab hanging off the top edge of the composer card, above input and send.
	if hostBtn.Bounds.Y+hostBtn.Bounds.H > inputRect.Y || projBtn.Bounds.Y+projBtn.Bounds.H > inputRect.Y || sendRect.Y < inputRect.Y {
		t.Fatalf("context selectors should sit in status tab above composer input: host=%+v proj=%+v input=%+v send=%+v", hostBtn.Bounds, projBtn.Bounds, inputRect, sendRect)
	}

	clickInfo(projBtn)
	if a.open || !a.projectMenu.Open.Peek() || a.machineMenu.Open.Peek() {
		t.Fatalf("project trigger must open menu, not modal dialog: modal=%v menu=%v", a.open, a.projectMenu.Open.Peek())
	}
	if !v.HasText(a.tr("createProject")) || !v.HasText(a.tr("chooseLocalFolder")) {
		t.Fatalf("project menu missing bottom actions: %v", v.Texts())
	}
	// Click "beta" option row.
	pickedBeta := false
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleListItem && info.Name == "beta" {
			clickInfo(info)
			pickedBeta = true
			break
		}
	}
	if !pickedBeta || a.workspace != 1 || a.projectMenu.Open.Peek() || a.open {
		t.Fatalf("project menu pick failed: picked=%v workspace=%d open=%v modal=%v", pickedBeta, a.workspace, a.projectMenu.Open.Peek(), a.open)
	}

	projBtn, _ = findMenuBtn("beta")
	clickInfo(projBtn)
	mb, okMB := findMenuBtn("Local-Desk")
	if !okMB {
		t.Fatal("machine menu button missing")
	}
	clickInfo(mb)
	if !a.machineMenu.Open.Peek() || a.projectMenu.Open.Peek() {
		t.Fatalf("machine menu should open exclusively: machine=%v project=%v", a.machineMenu.Open.Peek(), a.projectMenu.Open.Peek())
	}
	machineTarget := false
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleListItem && info.Name == "Build-Box" {
			clickInfo(info)
			machineTarget = true
			break
		}
	}
	if !machineTarget || a.host != "Build-Box" || a.machineMenu.Open.Peek() {
		t.Fatalf("machine pick failed: found=%v host=%q open=%v", machineTarget, a.host, a.machineMenu.Open.Peek())
	}
}

func TestPreviewPromptContextMenus(t *testing.T) {
	dir := os.Getenv("BRUS_PREVIEW_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := &app{
		host:   "Local-Desk",
		chosen: true,
		lang:   2,
		targets: []Target{
			{Name: "Local-Desk"},
			{Name: "Build-Box"},
		},
		info: durable.Info{
			Workspaces: []string{"brus", "magpie", "design-assets"},
			Models:     []string{"kimi/kimi-k3.2-flash"},
		},
	}
	v := ui.NewTester(a.view, 1100, 760)
	v.SetDark(false)
	for range 4 {
		v.Frame()
	}
	save := func(name string) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, v.Image())
	}
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleMenuButton && info.Name == "brus" {
			v.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
			break
		}
	}
	for range 3 {
		v.Frame()
	}
	save("prompt-context-project-menu")
	a.projectMenu.Close()
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleMenuButton && info.Name == "Local-Desk" {
			v.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
			break
		}
	}
	for range 3 {
		v.Frame()
	}
	save("prompt-context-machine-menu")
}

func TestPromptContextCardCenteredWithRightPanels(t *testing.T) {
	for _, tc := range []struct {
		name       string
		winW       float32
		summary    bool
		side       bool
		wantRightW float32
	}{
		{name: "summary-wide", winW: 1700, summary: true, wantRightW: 335},
		{name: "summary-narrow", winW: 1260, summary: true, wantRightW: 335},
		{name: "sidebar-wide", winW: 2100, side: true, wantRightW: 920},
		{name: "sidebar-narrow", winW: 1500, side: true, wantRightW: 750},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{
				host:        "Local",
				chosen:      true,
				lang:        1,
				summaryOpen: tc.summary,
				sideOpen:    tc.side,
				sideTab:     "review",
				sideTabs:    []string{"review"},
				info:        durable.Info{Workspaces: []string{"brus"}, Models: []string{"m1"}},
			}
			v := ui.NewTester(a.view, tc.winW, 900)
			for range 5 {
				v.Frame()
			}
			attachRect, sendRect := ui.Rect{}, ui.Rect{}
			okAttach, okSend := false, false
			for _, info := range v.AccessAll() {
				if info.Role != ui.RoleButton {
					continue
				}
				if info.Name == testTr(a, "attach") {
					attachRect, okAttach = info.Bounds, true
				}
				if info.Name == testTr(a, "send") {
					sendRect, okSend = info.Bounds, true
				}
			}
			if !okAttach || !okSend {
				t.Fatalf("composer toolbar buttons missing: attach=%v send=%v (%v)", okAttach, okSend, v.Texts())
			}
			// Attach sits at the card's left content edge and Send at its right content edge,
			// with equal 10px card padding (plus 1px border) on both sides.
			leftEdge := attachRect.X
			endEdge := sendRect.X + sendRect.W

			const leftW = 260
			paneLeft := float32(leftW)
			paneRight := tc.winW - tc.wantRightW
			wantCenter := (paneLeft + paneRight) / 2
			gotCenter := (leftEdge + endEdge) / 2
			if math.Abs(float64(gotCenter-wantCenter)) > 2 {
				t.Fatalf("composer content center = %.1f, want %.1f (span=[%.1f, %.1f] pane=[%.1f, %.1f])", gotCenter, wantCenter, leftEdge, endEdge, paneLeft, paneRight)
			}
			if paneRight-paneLeft-2*28 <= 760 {
				// Below max card width, card keeps 28px gutters plus 11px inner edge = 39px.
				if math.Abs(float64(leftEdge-(paneLeft+39))) > 2 || math.Abs(float64(endEdge-(paneRight-39))) > 2 {
					t.Fatalf("narrow pane content insets not symmetric: left=%.1f right=%.1f want [%.1f, %.1f]", leftEdge, endEdge, paneLeft+39, paneRight-39)
				}
			}
		})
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
