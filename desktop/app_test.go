package desktop

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/components/dogart"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestNative(t *testing.T) {
	a := &app{host: "Local"}
	v := ui.NewTester(a.view, 1150, 780)
	v.Frame()
	if !v.HasText(testTr(a, "emptyHomeTitle")) {
		t.Fatal(v.Texts())
	}
	a.chosen = true
	a.syncState()
	v.Frame()
	if rect, ok := v.Find(testTr(a, "send")); !ok || rect.Y < 380 || rect.Y > 540 {
		t.Fatalf("empty composer not vertically centered: %+v", rect)
	}
	if !v.HasText(testTr(a, "newChat")) {
		t.Fatal(v.Texts())
	}
	a.snap.Session = durable.Session{ID: "test", Status: "waiting"}
	a.snap.Approval = "task"
	a.snap.Entries = []durable.Entry{{Message: assistantMsg("**Hello**")}}
	a.snap.Partial = "working"
	a.syncState()
	v.SetDark(true)
	v.Frame()
	if !v.HasText(testTr(a, "approveOnce")) {
		t.Fatal(v.Texts())
	}
}

func TestReview(t *testing.T) {
	a := &app{host: "Test", sideOpen: true, sideTab: "review", sideTabs: []string{"review"}, diff: &editor.DiffState{Old: editor.NewBuffer("before"), New: editor.NewBuffer("after"), Layout: editor.DiffUnified}}
	a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
	a.snap = durable.Snapshot{Session: durable.Session{ID: "id", Title: "Edit", Status: "waiting"}, Change: &durable.Change{Path: "file.go", Task: "task"}, Approval: "task", Tasks: []durable.Task{{Kind: "tool", State: "waiting"}}}
	v := ui.NewTester(a.view, 1150, 780)
	v.Frame()
	for _, label := range []string{testTr(a, "approveOnce"), testTr(a, "reject"), "file.go", testTr(a, "diff"), testTr(a, "proposal"), testTr(a, "review")} {
		if !v.HasText(label) {
			t.Fatal(label, v.Texts())
		}
	}
	if v.HasText(testTr(a, "runDetails")) {
		t.Fatal("run details should be removed from right sidebar", v.Texts())
	}
	if n := countAccessButton(v.AccessAll(), testTr(a, "approveOnce")); n != 1 {
		t.Fatalf("Review diff should show exactly one Approve once CTA, got %d", n)
	}
	a.openSideTab("files")
	a.bump()
	a.theme = 2
	a.syncState()
	v.Frame()
	if n := countAccessButton(v.AccessAll(), testTr(a, "approveOnce")); n != 1 {
		t.Fatalf("expected single inline approval on Files tab, got %d (%v)", n, v.Texts())
	}
}

func TestNavigation(t *testing.T) {
	a := &app{host: "Local", targets: []Target{{Name: "Local"}}, info: durable.Info{Workspaces: []string{"demo", "service"}, Models: []string{"test-model"}}}
	v := ui.NewTester(a.view, 820, 620)
	v.Frame()
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
		v.Frame()
	}
	if pr, ok := v.Find(testTr(a, "projects")); ok {
		v.MoveTo(ui.Point{X: pr.X + pr.W/2, Y: pr.Y + pr.H/2})
		v.Frame()
	}
	click(testTr(a, "createProject"))
	if !a.createProjOpen || !v.HasText(testTr(a, "createProject")) || !v.HasText(testTr(a, "projectName")) || !v.HasText(testTr(a, "sourceFolder")) {
		t.Fatalf("expected create project dialog, open=%v texts=%v", a.createProjOpen, v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.createProjOpen {
		t.Fatal("Escape did not close create project dialog")
	}
	click(testTr(a, "newChat"))
	if !a.chosen || !v.HasText(testTr(a, "send")) {
		t.Fatal(a.chosen, v.Texts())
	}
	a.input = "Keep draft"
	a.syncState()
	v.Frame()
	click(testTr(a, "settings"))
	if !v.HasText(testTr(a, "pageGeneral")) || !v.HasText(testTr(a, "pagePlugins")) {
		t.Fatal(v.Texts())
	}
	click(testTr(a, "pageAppearance"))
	click(testTr(a, "themeDark"))
	click(testTr(a, "backToChat"))
	if a.input != "Keep draft" || a.theme != 2 {
		t.Fatal(a.input, a.theme)
	}
	v.Key(ui.Cmd, ui.KeyK)
	v.Frame()
	if !a.open {
		t.Fatal(v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	if a.open {
		t.Fatal(v.Texts())
	}
	v.Key(ui.Cmd, ui.KeyN)
	if a.input != "" {
		t.Fatal(a.input)
	}
}

func TestNativeWindowWithHistory(t *testing.T) {
	a := &app{host: "Local", sessions: []durable.Session{{ID: "1", Title: "History chat", Workspace: "demo", Status: "completed"}}}
	opts := windowOptions(a.view)
	v := ui.NewTester(a.view, 1240, 820)
	p := opts.TrafficLightPosition
	if p == nil || 2*p.Y+14 != 40 || opts.TitleBarHeight != 40 {
		t.Fatal("unexpected native title bar geometry", p)
	}
	v.SetTitleBar(ui.TitleBar{Height: float32(2*p.Y + 14), Left: 72, Bottom: 27})
	v.Frame()
	if !v.HasText("History chat") || !v.HasText(testTr(a, "emptyHomeTitle")) {
		t.Fatal(v.Texts())
	}
	if rect, ok := v.Find(testTr(a, "newChat")); !ok || rect.Y > 40 {
		t.Fatalf("new chat button should sit in top bar: %+v", rect)
	}
	if rect, ok := v.Find(testTr(a, "squad")); !ok || rect.Y < 40 {
		t.Fatalf("sidebar squad section offset: %+v", rect)
	}
	a.snap.Session = a.sessions[0]
	a.snap.Entries = []durable.Entry{{Message: assistantMsg("## Content\n\nCode sample")}}
	a.syncState()
	v.Frame()
	if !v.HasText(testTr(a, "send")) || v.HasText(testTr(a, "emptyHomeTitle")) {
		t.Fatal(v.Texts())
	}
}

func TestSidebarTopControls(t *testing.T) {
	a := &app{host: "Local", sessions: []durable.Session{{ID: "1", Title: "History chat", Workspace: "demo", Status: "completed"}}}
	v := ui.NewTester(a.view, 1240, 820)
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 72, Bottom: 27})
	v.Frame()
	search, ok := v.Find(testTr(a, "search"))
	if !ok {
		t.Fatal("sidebar search button missing", v.Texts())
	}
	collapse, ok := v.Find(testTr(a, "collapseSidebar"))
	if !ok {
		t.Fatal("sidebar collapse button missing", v.Texts())
	}
	if search.X >= collapse.X || search.Y > 40 || collapse.Y > 40 {
		t.Fatalf("sidebar top buttons misplaced: search=%+v collapse=%+v", search, collapse)
	}
	v.Frame()
	img := v.Image()
	sidebarBg := img.RGBAAt(12, 700)
	searchBg := img.RGBAAt(int(search.X+2), int(search.Y+search.H/2))
	settings, ok := v.Find(testTr(a, "settings"))
	if !ok {
		t.Fatal("sidebar settings button missing", v.Texts())
	}
	settingsBg := img.RGBAAt(int(settings.X+2), int(settings.Y+settings.H/2))
	if searchBg != sidebarBg || settingsBg != sidebarBg {
		t.Fatalf("search/settings should have transparent background at rest: sidebar=%v search=%v settings=%v", sidebarBg, searchBg, settingsBg)
	}
	borderColor := img.RGBAAt(259, 400)
	if img.RGBAAt(259, 0) != borderColor || img.RGBAAt(259, 819) != borderColor || img.RGBAAt(258, 400) == borderColor {
		t.Fatalf("sidebar divider should span full window height at x=259: top=%v mid=%v bottom=%v", img.RGBAAt(259, 0), borderColor, img.RGBAAt(259, 819))
	}
	if err := v.Click(testTr(a, "collapseSidebar")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, ok := v.Find(testTr(a, "newChat")); ok {
		t.Fatal("sidebar should be hidden")
	}
	expand, ok := v.Find(testTr(a, "expandSidebar"))
	if !ok || expand.X < 72 {
		t.Fatalf("expand button should sit right of traffic lights: %+v", expand)
	}
	if err := v.Click(testTr(a, "expandSidebar")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click(testTr(a, "search")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.open {
		t.Fatal("search button should open palette")
	}
	a.open = false
	a.snap.Session = a.sessions[0]
	a.snap.Session.Title = "Top bar chat tab"
	a.snap.Entries = []durable.Entry{{Message: ai.NewUserMessage("hello")}}
	a.syncState()
	v.Frame()
	if _, ok := v.Find(testTr(a, "hostLocal")); ok {
		t.Fatal("sidebar footer local profile should be removed")
	}
	title, ok := v.Find("Top bar chat tab")
	if !ok || title.Y < 0 || title.Y > 1 || title.H < 39 {
		t.Fatalf("session tab title should sit inside the 40px top bar: %+v", title)
	}
	img = v.Image()
	if img.RGBAAt(500, 39) != img.RGBAAt(500, 40) || img.RGBAAt(500, 40) != img.RGBAAt(500, 120) {
		t.Fatalf("top bar and conversation should share background without a divider: %v %v %v", img.RGBAAt(500, 39), img.RGBAAt(500, 40), img.RGBAAt(500, 120))
	}
}

func TestModelPicker(t *testing.T) {
	a := &app{host: "Local", info: durable.Info{Workspaces: []string{"demo"}, Models: []string{"first", "provider/second", "provider/third"}}}
	a.chosen = true
	a.input = "Draft"
	v := ui.NewTester(a.view, 820, 620)
	v.Frame()
	if err := v.Click(testTr(a, "pickerTriggerLabel")); err != nil {
		t.Fatal(err)
	}
	if err := v.Click(testTr(a, "pickerSearchLabel")); err != nil {
		t.Fatal(err)
	}
	v.Type("provider")
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if a.open || a.model != 2 || a.input != "Draft" {
		t.Fatal("model selection failed", a.model, v.Texts())
	}
}

func TestSidebarItemSpacingMatchesSettings(t *testing.T) {
	a := &app{
		host: "Local",
		info: durable.Info{Workspaces: []string{"demo", "service"}},
		sessions: []durable.Session{
			{ID: "1", Title: "History 1", Workspace: "demo", Status: "completed"},
			{ID: "2", Title: "History 2", Workspace: "demo", Status: "completed"},
		},
	}
	v := ui.NewTester(a.view, 1000, 700)
	v.Frame()

	gap := func(first, second string) float32 {
		t.Helper()
		r1, ok1 := v.Find(first)
		r2, ok2 := v.Find(second)
		if !ok1 || !ok2 {
			t.Fatalf("missing sidebar items %q (%v) or %q (%v); texts=%v", first, ok1, second, ok2, v.Texts())
		}
		return r2.Y - (r1.Y + r1.H)
	}

	projGap := gap("demo", "History 1")
	chatGap := gap("History 1", "History 2")

	a.page = "general"
	a.syncState()
	v.Frame()

	settingsGap := gap(testTr(a, "pageGeneral"), testTr(a, "pageAppearance"))
	if projGap != 2 || chatGap != 2 || settingsGap != 2 {
		t.Fatalf("sidebar item gaps mismatch: projects=%v chats=%v settings=%v (want 2)", projGap, chatGap, settingsGap)
	}
}

func TestAppIconAvailable(t *testing.T) {
	data := dogart.AppIconPNG()
	if len(data) == 0 {
		t.Fatal("expected non-empty app icon PNG")
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatalf("invalid app icon PNG: %v", err)
	}
}
