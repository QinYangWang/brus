package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func conversationTester(a *app, width, height float32) *ui.Tester {
	a.init()
	return ui.NewTester(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Grow(1)).Children(func() { a.conversation() })
			ui.Show(func() bool {
				a.rev.Get()
				return a.sideOpen
			}, func() {
				a.sidePanel(func() float32 { return 420 })
			})
		})
	}, width, height)
}

func TestConversationSuggestionsFillDraft(t *testing.T) {
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
	}
	v := conversationTester(a, 900, 700)
	v.Frame()
	if !v.HasText("今天想做什么？") || !v.HasText("梳理项目结构与入口") {
		t.Fatal(v.Texts())
	}
	if err := v.Click("梳理项目结构与入口"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if a.input != "梳理项目结构与入口" || a.snap.Session.ID != "" || a.busy {
		t.Fatalf("suggestion did not fill the draft: input=%q session=%q busy=%v", a.input, a.snap.Session.ID, a.busy)
	}
}

func TestConversationFoldsLongToolOutput(t *testing.T) {
	tail := "尾部标记"
	content := "第一行\n" + strings.Repeat("输出片段", 180) + "\n" + tail
	a := &app{
		host: "Local",
		snap: durable.Snapshot{
			Session: durable.Session{ID: "session", Title: "工具会话", Status: "completed"},
			Entries: []durable.Entry{{
				ID:      7,
				Message: ai.Message{Role: "tool", Content: content},
			}},
		},
	}
	v := conversationTester(a, 900, 700)
	v.Frame()
	if v.HasText(tail) {
		t.Fatal("collapsed trace should not show tail", v.Texts())
	}
	if err := v.Click("展开工具输出"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	v.Advance(300 * time.Millisecond)
	v.Frame()
	if !v.HasText(tail) {
		t.Fatal("expanded trace should show full tool output", v.Texts())
	}
	if err := v.Click("折叠工具输出"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	v.Advance(300 * time.Millisecond)
	v.Frame()
	if v.HasText(tail) {
		t.Fatal("re-collapsed trace should hide tail", v.Texts())
	}
}

func TestConversationShowsStreamingAndFailure(t *testing.T) {
	a := &app{snap: durable.Snapshot{
		Session: durable.Session{ID: "session", Title: "运行", Status: "running"},
		Partial: "正在生成内容",
	}}
	v := conversationTester(a, 900, 700)
	v.Frame()
	for _, text := range []string{"运行中", "正在接收 Brus 的回复…", "Brus"} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
	a.snap.Session.Status = "failed"
	a.snap.Partial = ""
	a.notice = "连接中断"
	a.syncState()
	v.Frame()
	for _, text := range []string{"运行失败", "连接中断"} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
}

func TestConversationKeepsApprovalArgumentsAndDiff(t *testing.T) {
	a := &app{
		host:  "Test",
		panel: 1,
		diff: &editor.DiffState{
			Old:    editor.NewBuffer("before"),
			New:    editor.NewBuffer("after"),
			Layout: editor.DiffUnified,
		},
		snap: durable.Snapshot{
			Session:   durable.Session{ID: "id", Title: "Edit", Status: "waiting"},
			Change:    &durable.Change{Path: "file.go", Task: "task"},
			Approval:  "task",
			Arguments: `{"path":"file.go"}`,
		},
	}
	a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
	a.sideOpen = true
	a.sideTab = "变更"
	v := conversationTester(a, 1150, 780)
	v.Frame()
	for _, text := range []string{"差异", "提案", "file.go", "等待审批", `{"path":"file.go"}`, "仅批准一次", "拒绝"} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
	a.snap.Session.Status = "unknown"
	a.syncState()
	v.Frame()
	if !v.HasText("我已核实执行结果") || !v.HasText("待核实") {
		t.Fatal(v.Texts())
	}
}

func TestRunInspectorShowsUsageTasksAndChildEntry(t *testing.T) {
	a := &app{
		sessions: []durable.Session{{ID: "child", Title: "子任务", Status: "running"}},
		snap: durable.Snapshot{
			Session: durable.Session{
				ID: "parent", Title: "Parent", Workspace: "demo", Model: "test-model",
				Run: "run-1", Status: "completed", Parent: "root",
			},
			Sequence: 9,
			Usage:    ai.Usage{Input: 100, Output: 20, CostUSD: 0.001},
			Entries:  []durable.Entry{{Tokens: 42}},
			Tasks: []durable.Task{{
				ID: "task-1", Kind: "tool", State: "waiting", Policy: "verify",
				Attempt: 2, Path: "file.go", Child: "child",
			}},
		},
	}
	v := ui.NewTester(a.runInspector, 300, 700)
	v.Frame()
	for _, text := range []string{
		"运行详情", "demo", "test-model", "run-1", "事件  9",
		"合计 120 tokens", "本页 42 tokens", "输入 100 · 输出 20", "$0.00100",
		"分叉会话", "返回父会话", "任务", "0/1 完成",
		"工具", "等待审批", "权限 审批后写入", "尝试 2", "file.go",
		"子会话  子任务 · 运行中", "打开子会话",
	} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
}
