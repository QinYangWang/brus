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

func TestConversationEmptyCentersComposerWithoutHeroOrToolbarControls(t *testing.T) {
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
	}
	v := conversationTester(a, 1100, 800)
	v.Frame()
	for _, gone := range []string{"What would you like to do?", "Map project structure and entrypoints", "Find in conversation", "Hide thinking", "Conversation view options"} {
		if v.HasText(gone) {
			t.Fatalf("unexpected removed element %q visible: %v", gone, v.Texts())
		}
	}
	rect, ok := v.Find(testTr(a, "msgLabel"))
	if !ok {
		t.Fatalf("composer input not found: %v", v.Texts())
	}
	cy := rect.Y + rect.H/2
	if cy < 240 || cy > 560 {
		t.Fatalf("empty composer not vertically centered: centerY=%v rect=%+v", cy, rect)
	}
	v.Key(ui.Cmd, ui.KeyF)
	v.Frame()
	if v.HasText("Find query") || v.HasText("0/0") {
		t.Fatal("Cmd+F must not open find bar after removal")
	}
}

func TestConversationFoldsLongToolOutput(t *testing.T) {
	tail := "tail marker"
	content := "first line\n" + strings.Repeat("output fragment", 180) + "\n" + tail
	a := &app{
		host: "Local",
		snap: durable.Snapshot{
			Session: durable.Session{ID: "session", Title: "tool session", Status: "completed"},
			Entries: []durable.Entry{{
				ID:      7,
				Message: toolMsg("", content),
			}},
		},
	}
	v := conversationTester(a, 900, 700)
	v.Frame()
	if v.HasText(tail) {
		t.Fatal("collapsed trace should not show tail", v.Texts())
	}
	if err := v.Click(testTr(a, "expandToolOut")); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	v.Advance(300 * time.Millisecond)
	v.Frame()
	if !v.HasText(tail) {
		t.Fatal("expanded trace should show full tool output", v.Texts())
	}
	if err := v.Click(testTr(a, "collapseToolOut")); err != nil {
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
		Session: durable.Session{ID: "session", Title: translate(localeZhHans, "run"), Status: "running"},
		Partial: "Generating content",
	}}
	v := conversationTester(a, 900, 700)
	v.Frame()
	for _, text := range []string{testTr(a, "statusRunning"), testTr(a, "receivingReply"), "Brus"} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
	a.snap.Session.Status = "failed"
	a.snap.Partial = ""
	a.notice = "Connection lost"
	a.syncState()
	v.Frame()
	for _, text := range []string{testTr(a, "runFailed"), "Connection lost"} {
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
	a.sideTab = testTr(a, "kindChange")
	v := conversationTester(a, 1150, 780)
	v.Frame()
	for _, text := range []string{testTr(a, "diff"), testTr(a, "proposal"), "file.go", testTr(a, "statusWaiting"), `{"path":"file.go"}`, testTr(a, "approveOnce"), testTr(a, "reject")} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
	a.snap.Session.Status = "unknown"
	a.syncState()
	v.Frame()
	if !v.HasText(testTr(a, "approveVerified")) || !v.HasText(testTr(a, "statusUnknown")) {
		t.Fatal(v.Texts())
	}
}

func TestSummaryShowsOverviewUsageAndParentEntry(t *testing.T) {
	a := &app{
		summaryOpen: true,
		snap: durable.Snapshot{
			Session: durable.Session{
				ID: "parent", Title: "Parent", Workspace: "demo", Model: "openai/gpt-4.1",
				Run: "run-1", Status: "completed", Parent: "root",
			},
			Sequence: 9,
			Usage:    ai.Usage{Input: 100, Output: 20, CostUSD: 0.001},
			Entries:  []durable.Entry{{Tokens: 42}},
			Change:   &durable.Change{Path: "file.go", Original: "a\n", Proposed: "a\nb\n"},
			Approval: "task-1",
		},
	}
	a.init()
	v := ui.NewTester(a.summaryPanel, 336, 700)
	v.Frame()
	for _, text := range []string{
		testTr(a, "summary"), testTr(a, "overview"), testTr(a, "review"), testTr(a, "tabFiles"), testTr(a, "tabTerminal"), testTr(a, "outputs"),
		"demo", "gpt-4.1", testTr(a, "statusCompleted"), "120", "100", "20", "83%", "17%", "$0.0010", testTr(a, "backToParent"),
	} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
}
