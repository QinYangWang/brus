package desktop

import (
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"testing"
)

func TestNative(t *testing.T) {
	a := &app{host: "Local"}
	v := ui.NewTester(a.view, 1150, 780)
	v.Frame()
	if !v.HasText("添加项目以开始使用") {
		t.Fatal(v.Texts())
	}
	a.chosen = true
	a.syncState()
	v.Frame()
	if rect, ok := v.Find("发送"); !ok || rect.Y < 680 || rect.Y > 770 {
		t.Fatalf("composer outside footer: %+v", rect)
	}
	if !v.HasText("新建对话") {
		t.Fatal(v.Texts())
	}
	a.snap.Session = durable.Session{ID: "test", Status: "waiting"}
	a.snap.Approval = "task"
	a.snap.Entries = []durable.Entry{{Message: ai.Message{Role: "assistant", Content: "**Hello**"}}}
	a.snap.Partial = "working"
	a.syncState()
	v.SetDark(true)
	v.Frame()
	if !v.HasText("仅批准一次") {
		t.Fatal(v.Texts())
	}
}

func TestReview(t *testing.T) {
	a := &app{host: "Test", sideOpen: true, sideTab: "files", diff: &editor.DiffState{Old: editor.NewBuffer("before"), New: editor.NewBuffer("after"), Layout: editor.DiffUnified}}
	a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
	a.snap = durable.Snapshot{Session: durable.Session{ID: "id", Title: "Edit", Status: "waiting"}, Change: &durable.Change{Path: "file.go", Task: "task"}, Approval: "task", Tasks: []durable.Task{{Kind: "tool", State: "waiting"}}}
	v := ui.NewTester(a.view, 1150, 780)
	v.Frame()
	for _, label := range []string{"仅批准一次", "拒绝", "file.go", "差异", "提案", "文件与变更"} {
		if !v.HasText(label) {
			t.Fatal(label, v.Texts())
		}
	}
	if v.HasText("运行详情") {
		t.Fatal("run details should be removed from right sidebar", v.Texts())
	}
	a.sideShowFileList = true
	a.theme = 2
	a.syncState()
	v.Frame()
	if !v.HasText("file.go") || !v.HasText("仅批准一次") {
		t.Fatal("expected inline approval when viewing file list instead of diff", v.Texts())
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
	if pr, ok := v.Find("项目"); ok {
		v.MoveTo(ui.Point{X: pr.X + pr.W/2, Y: pr.Y + pr.H/2})
		v.Frame()
	}
	click("创建项目")
	if !a.createProjOpen || !v.HasText("创建项目") || !v.HasText("项目名称") || !v.HasText("源文件夹") {
		t.Fatalf("expected create project dialog, open=%v texts=%v", a.createProjOpen, v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.createProjOpen {
		t.Fatal("Escape did not close create project dialog")
	}
	click("新建对话")
	if !a.chosen || !v.HasText("发送") {
		t.Fatal(a.chosen, v.Texts())
	}
	a.input = "保留草稿"
	a.syncState()
	v.Frame()
	click("设置")
	if !v.HasText("通用") || !v.HasText("插件") {
		t.Fatal(v.Texts())
	}
	click("外观")
	click("深色")
	click("返回对话")
	if a.input != "保留草稿" || a.theme != 2 {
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
	a := &app{host: "Local", sessions: []durable.Session{{ID: "1", Title: "历史对话", Workspace: "demo", Status: "completed"}}}
	opts := windowOptions(a.view)
	v := ui.NewTester(a.view, 1240, 820)
	p := opts.TrafficLightPosition
	if p == nil || 2*p.Y+14 != 40 || opts.TitleBarHeight != 40 {
		t.Fatal("unexpected native title bar geometry", p)
	}
	v.SetTitleBar(ui.TitleBar{Height: float32(2*p.Y + 14), Left: 72, Bottom: 27})
	v.Frame()
	if !v.HasText("历史对话") || !v.HasText("添加项目以开始使用") {
		t.Fatal(v.Texts())
	}
	if rect, ok := v.Find("新建对话"); !ok || rect.Y > 40 {
		t.Fatalf("new chat button should sit in top bar: %+v", rect)
	}
	if rect, ok := v.Find("汪汪队"); !ok || rect.Y < 40 {
		t.Fatalf("sidebar squad section offset: %+v", rect)
	}
	a.snap.Session = a.sessions[0]
	a.snap.Entries = []durable.Entry{{Message: ai.Message{Role: "assistant", Content: "## 内容\n\n代码示例"}}}
	a.syncState()
	v.Frame()
	if !v.HasText("发送") || v.HasText("添加项目以开始使用") {
		t.Fatal(v.Texts())
	}
}

func TestSidebarTopControls(t *testing.T) {
	a := &app{host: "Local", sessions: []durable.Session{{ID: "1", Title: "历史对话", Workspace: "demo", Status: "completed"}}}
	v := ui.NewTester(a.view, 1240, 820)
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 72, Bottom: 27})
	v.Frame()
	search, ok := v.Find("搜索")
	if !ok {
		t.Fatal("sidebar search button missing", v.Texts())
	}
	collapse, ok := v.Find("收起侧边栏")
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
	settings, ok := v.Find("设置")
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
	if err := v.Click("收起侧边栏"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, ok := v.Find("新建对话"); ok {
		t.Fatal("sidebar should be hidden")
	}
	expand, ok := v.Find("展开侧边栏")
	if !ok || expand.X < 72 {
		t.Fatalf("expand button should sit right of traffic lights: %+v", expand)
	}
	if err := v.Click("展开侧边栏"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.open {
		t.Fatal("search button should open palette")
	}
	a.open = false
	a.snap.Session = a.sessions[0]
	a.snap.Session.Title = "顶栏会话标签"
	a.snap.Entries = []durable.Entry{{Message: ai.Message{Role: "user", Content: "你好"}}}
	a.syncState()
	v.Frame()
	if _, ok := v.Find("本地"); ok {
		t.Fatal("sidebar footer local profile should be removed")
	}
	title, ok := v.Find("顶栏会话标签")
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
	a.input = "草稿"
	v := ui.NewTester(a.view, 820, 620)
	v.Frame()
	if err := v.Click("选择模型与思考等级"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("搜索模型"); err != nil {
		t.Fatal(err)
	}
	v.Type("provider")
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if a.open || a.model != 2 || a.input != "草稿" {
		t.Fatal("model selection failed", a.model, v.Texts())
	}
}

func TestSidebarItemSpacingMatchesSettings(t *testing.T) {
	a := &app{
		host: "Local",
		info: durable.Info{Workspaces: []string{"demo", "service"}},
		sessions: []durable.Session{
			{ID: "1", Title: "历史 1", Workspace: "demo", Status: "completed"},
			{ID: "2", Title: "历史 2", Workspace: "demo", Status: "completed"},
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

	projGap := gap("demo", "历史 1")
	chatGap := gap("历史 1", "历史 2")

	a.page = "general"
	a.syncState()
	v.Frame()

	settingsGap := gap("通用", "外观")
	if projGap != 2 || chatGap != 2 || settingsGap != 2 {
		t.Fatalf("sidebar item gaps mismatch: projects=%v chats=%v settings=%v (want 2)", projGap, chatGap, settingsGap)
	}
}
