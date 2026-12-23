package desktop

import (
	"context"
	"slices"
	"testing"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

type mockWorkspacesClient struct {
	client.Client
	info durable.Info
}

func (m *mockWorkspacesClient) AddWorkspace(_ context.Context, name, root string) (durable.Info, error) {
	if !slices.Contains(m.info.Workspaces, name) {
		m.info.Workspaces = append(m.info.Workspaces, name)
	}
	_ = root
	return m.info, nil
}

func TestProjectsListAllAuthorizedWorkspaces(t *testing.T) {
	a := &app{
		host: "Local", page: "项目",
		info: durable.Info{Workspaces: []string{"demo", "service", "unused"}},
		sessions: []durable.Session{
			{ID: "s1", Title: "演示会话", Workspace: "demo", Status: "completed"},
		},
	}
	names := a.projects()
	if len(names) != 3 || names[0] != "demo" || names[1] != "service" || names[2] != "unused" {
		t.Fatalf("authorized workspaces = %v", names)
	}
	v := ui.NewTester(a.view, 1000, 720)
	v.Frame()
	for _, name := range names {
		if !v.HasText(name) {
			t.Fatalf("project page missing %q: %v", name, v.Texts())
		}
	}
}

func TestSessionSidebarFiltersByProject(t *testing.T) {
	wc := &mockWorkspacesClient{info: durable.Info{Workspaces: []string{"demo", "service", "unused"}}}
	a := &app{
		host: "Local",
		c:    wc,
		targets: []Target{
			{Name: "Local", Client: wc},
			{Name: "Remote"},
		},
		info: wc.info,
		sessions: []durable.Session{
			{ID: "s1", Title: "演示会话", Workspace: "demo", Status: "completed"},
			{ID: "s2", Title: "服务会话", Workspace: "service", Status: "running"},
		},
	}
	v := ui.NewTester(a.view, 1000, 720)
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		v.Frame()
	}
	v.Frame()
	if v.HasText("全部会话") || v.HasText("最近对话") {
		t.Fatalf("All chats and Recent chats should be removed: %v", v.Texts())
	}
	if !v.HasText("演示会话") || !v.HasText("服务会话") {
		t.Fatalf("sessions should be listed under projects: %v", v.Texts())
	}
	// Collapse and expand project group.
	click("demo")
	if v.HasText("演示会话") {
		t.Fatalf("collapsing demo should hide its sessions: %v", v.Texts())
	}
	click("demo")
	if !v.HasText("演示会话") {
		t.Fatalf("expanding demo should show its sessions: %v", v.Texts())
	}

	// Running session shows spinner when not hovered; hover swaps to Archive and More.
	if _, ok := v.Find("Loading"); !ok {
		t.Fatalf("running session should show loading spinner: %v", v.Texts())
	}
	if err := v.Hover("服务会话"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, ok := v.Find("Loading"); ok {
		t.Fatal("loading spinner should hide while running session is hovered")
	}
	if _, ok := v.Find("归档 服务会话"); !ok {
		t.Fatalf("hovering session should show archive button: %v", v.Texts())
	}
	if _, ok := v.Find("更多操作 服务会话"); !ok {
		t.Fatalf("hovering session should show more button: %v", v.Texts())
	}

	// Archive hides session from sidebar.
	if err := v.Hover("演示会话"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	click("归档 演示会话")
	if v.HasText("演示会话") {
		t.Fatalf("archived session should be hidden: %v", v.Texts())
	}

	// Hovering Projects header reveals Create project button and opens the dialog.
	if _, ok := v.Find("创建项目"); ok {
		t.Fatal("create project button should be hidden before hover")
	}
	if err := v.Hover("项目"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	click("创建项目")
	for _, want := range []string{"项目名称", "源文件夹", "服务器", "选择文件夹", "文件夹路径"} {
		if !v.HasText(want) {
			t.Fatalf("create project dialog missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("项目名称"); err != nil {
		t.Fatal(err)
	}
	v.Type("alpha")
	if err := v.Click("文件夹路径"); err != nil {
		t.Fatal(err)
	}
	v.Type("/tmp/alpha")
	v.Frame()
	// Submit button shares label "创建项目" inside the dialog.
	click("创建项目")
	if a.createProjOpen || !slices.Contains(a.info.Workspaces, "alpha") || !v.HasText("alpha") {
		t.Fatalf("create project failed: open=%v workspaces=%v err=%q texts=%v", a.createProjOpen, a.info.Workspaces, a.newProjError, v.Texts())
	}

	a.switchTarget(Target{Name: "Remote"})
	if a.sessionProject != "" || a.workspace != 0 || a.host != "Remote" {
		t.Fatalf("device switch did not reset filter: %q %d %q", a.sessionProject, a.workspace, a.host)
	}
}

func TestNavigationBackForwardPreservesDrafts(t *testing.T) {
	a := &app{
		host: "Local",
		info: durable.Info{Workspaces: []string{"demo", "service"}},
		sessions: []durable.Session{
			{ID: "s1", Title: "演示会话", Workspace: "demo", Status: "completed"},
			{ID: "s2", Title: "服务会话", Workspace: "service", Status: "completed"},
		},
	}
	v := ui.NewTester(a.view, 1000, 720)
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		v.Frame()
	}
	v.Frame()
	click("演示会话")
	a.input = "草稿甲"
	v.Frame()
	click("服务会话")
	if a.input != "" || a.snap.Session.ID != "s2" {
		t.Fatalf("switching session kept draft: %q %q", a.input, a.snap.Session.ID)
	}
	a.input = "草稿乙"
	v.Frame()
	v.Key(ui.Cmd, ui.KeyBracketLeft)
	v.Frame()
	if a.input != "草稿甲" || a.snap.Session.ID != "s1" {
		t.Fatalf("back draft = %q, session = %q", a.input, a.snap.Session.ID)
	}
	v.Key(ui.Cmd, ui.KeyBracketRight)
	v.Frame()
	if a.input != "草稿乙" || a.snap.Session.ID != "s2" {
		t.Fatalf("forward draft = %q, session = %q", a.input, a.snap.Session.ID)
	}

	click("设置")
	if canonicalPage(a.page) != "projects" || a.input != "草稿乙" {
		t.Fatalf("settings page = %q, draft = %q", a.page, a.input)
	}
	click("外观")
	v.Key(ui.Cmd, ui.KeyBracketLeft)
	v.Frame()
	if canonicalPage(a.page) != "projects" {
		t.Fatalf("back from appearance = %q", a.page)
	}
	v.Key(ui.Cmd, ui.KeyBracketRight)
	v.Frame()
	if canonicalPage(a.page) != "appearance" {
		t.Fatalf("forward to appearance = %q", a.page)
	}
	click("返回对话")
	if a.page != "" || a.snap.Session.ID != "s2" || a.input != "草稿乙" {
		t.Fatalf("return to conversation: page=%q session=%q draft=%q", a.page, a.snap.Session.ID, a.input)
	}
}

func TestSettingsProjectSearchAndSelection(t *testing.T) {
	a := &app{host: "Local", page: "项目", theme: 2, info: durable.Info{Workspaces: []string{"demo", "service"}}}
	v := ui.NewTester(a.view, 680, 600)
	v.Frame()
	if err := v.Click("查找项目"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Type("serv")
	v.Frame()
	if v.HasText("demo") || !v.HasText("service") {
		t.Fatal(v.Texts())
	}
	if err := v.Click("service"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.page != "" || a.workspace != 1 || !a.chosen {
		t.Fatal(a.page, a.workspace, a.chosen)
	}
}
