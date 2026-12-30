package desktop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestSummaryAndRightSidebar(t *testing.T) {
	closedTerms := 0
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
		newTerminal: func(dir string) (*components.TerminalSession, error) {
			return components.NewMockTerminalSession("zsh", dir, "mock terminal", func() {
				closedTerms++
			}), nil
		},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Title: "Notion API style display", Workspace: "demo", Model: "test-model", Status: "completed"},
			Change:  &durable.Change{Path: "README.md", Original: "a\nb\n", Proposed: "a\nc\nd\n"},
			Usage:   ai.Usage{Input: 12400, Output: 1850},
			Entries: []durable.Entry{
				{Message: ai.NewUserMessage("--- Attachment \"notes.txt\" ---\nbody content\n--- End of attachment ---\n\nSee https://example.com/spec")},
				{Message: assistantMsg("**Yes**, the closest approach is embedding.")},
			},
			Tasks: []durable.Task{
				{ID: "t1", Kind: "tool", State: "done", Path: "desktop/summary.go"},
			},
		},
	}
	v := ui.NewTester(a.view, 1400, 900)
	v.Frame()
	for _, gone := range []string{"Back", testTr(a, "actForward"), testTr(a, "refresh"), testTr(a, "runDetails")} {
		if _, ok := v.Find(gone); ok {
			t.Fatalf("top bar button %q should be removed: %v", gone, v.Texts())
		}
	}
	if err := v.Click(testTr(a, "summary")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	for _, want := range []string{testTr(a, "summary"), testTr(a, "overview"), testTr(a, "review"), testTr(a, "tabFiles"), testTr(a, "tabTerminal"), testTr(a, "outputs"), testTr(a, "sources"), "notes.txt", "https://example.com/spec", "14.2k"} {
		if !v.HasText(want) {
			t.Fatalf("summary missing %q: %v", want, v.Texts())
		}
	}
	if v.HasText(testTr(a, "subagents")) || v.HasText(testTr(a, "noSubagents")) {
		t.Fatalf("empty subagent section should stay hidden: %v", v.Texts())
	}
	if v.HasText(testTr(a, "backgroundTasks")) {
		t.Fatal("ordinary tools are not background tasks")
	}
	a.sessions = []durable.Session{{ID: "sub1", Parent: "s1", Title: "Child · Check retries", Status: "completed"}}
	a.snap.Tasks = append(a.snap.Tasks, durable.Task{ID: "t-sub", Kind: "tool", State: "done", Child: "sub1", Path: "delegate-hidden.txt"})
	a.toggleSummary() // close summary to also check mutual exclusion below
	a.summaryOpen = true
	a.bump()
	v.Frame()
	if !v.HasText(testTr(a, "subagents")) || !v.HasText("Check retries") {
		t.Fatalf("expected subagent section after children appear: %v", v.Texts())
	}
	if v.HasText("delegate-hidden.txt") {
		t.Fatalf("delegate child task must not be duplicated in Tasks: %v", v.Texts())
	}

	a.sessions = nil
	a.snap.Tasks = []durable.Task{{ID: "t1", Kind: "tool", State: "done", Path: "desktop/summary.go"}}
	a.bump()
	v.Frame()
	if err := v.Click(testTr(a, "rightSidebar")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.summaryOpen || !a.sideOpen {
		t.Fatal("right sidebar should close summary")
	}
	for _, want := range []string{testTr(a, "tabNew"), testTr(a, "searchFileOrURL"), testTr(a, "confirmOpen"), testTr(a, "tabFiles"), testTr(a, "review"), testTr(a, "tabTerminal")} {
		if !v.HasText(want) {
			t.Fatalf("right sidebar home missing %q: %v", want, v.Texts())
		}
	}
	for _, gone := range []string{testTr(a, "sideChat"), testTr(a, "runDetails"), testTr(a, "tabFilesChanges")} {
		if v.HasText(gone) {
			t.Fatalf("right sidebar home should no longer show %q: %v", gone, v.Texts())
		}
	}
	if err := v.Click(testTr(a, "tabTerminal")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if canonicalSideTab(a.sideTab) != "terminal" || !v.HasText("zsh") {
		t.Fatalf("terminal tab did not open: tab=%q texts=%v", a.sideTab, v.Texts())
	}
	a.openSideTab("new")
	a.bump()
	v.Frame()
	if err := v.Click(testTr(a, "review")); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if canonicalSideTab(a.sideTab) != "review" || !v.HasText("README.md") || !v.HasText("+2") {
		t.Fatal("Review tab did not open pending diff", a.sideTab, v.Texts())
	}
	if v.HasText("notes.txt") {
		t.Fatalf("Review changed-only tree should exclude attachments: %v", v.Texts())
	}
	a.openSideTab("new")
	a.bump()
	v.Frame()
	if err := v.Click(testTr(a, "tabFiles")); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if canonicalSideTab(a.sideTab) != "files" {
		t.Fatalf("Files tab did not open: %q", a.sideTab)
	}
	for _, want := range []string{"README.md", "summary.go", "notes.txt"} {
		if !v.HasText(want) {
			t.Fatalf("Files workspace tree missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click("notes.txt"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if a.sideSelectedFile != "notes.txt" || a.sideView == nil || a.sideView.Buffer.String() != "body content" || !v.HasText("Code editor") {
		t.Fatalf("Files preview missing attachment body: %q", a.sideSelectedFile)
	}
	for _, path := range []string{"README.md", "desktop/summary.go", "notes.txt"} {
		if _, ok := v.Find(path); !ok {
			t.Fatalf("tree row %q must stay visible alongside preview: %v", path, v.Texts())
		}
	}
	// Closing the terminal tab releases the terminal session.
	a.closeSideTabAt(0) // "new"
	for i, tab := range a.sideTabs {
		if canonicalSideTab(tab) == "terminal" {
			a.closeSideTabAt(i)
			break
		}
	}
	if closedTerms != 1 {
		t.Fatalf("expected closing terminal tab to close session once, got %d", closedTerms)
	}
	src := promptSources(a.snap.Entries)
	if len(src) != 2 || !strings.Contains(src[0].name, "http") {
		t.Fatalf("unexpected prompt sources: %+v", src)
	}
}

func TestSummaryToggleMutualExclusion(t *testing.T) {
	a := &app{host: "Local", sideOpen: true}
	a.toggleSummary()
	if !a.summaryOpen || a.sideOpen {
		t.Fatal(a.summaryOpen, a.sideOpen)
	}
	a.toggleSide()
	if a.summaryOpen || !a.sideOpen {
		t.Fatal(a.summaryOpen, a.sideOpen)
	}
}

func TestSummarySubagentsOverflowAndToggle(t *testing.T) {
	a := &app{summaryOpen: true}
	a.init()
	a.snap.Session = durable.Session{ID: "s1", Status: "completed"}
	for i := 0; i < 8; i++ {
		a.sessions = append(a.sessions, durable.Session{
			ID: fmt.Sprintf("sub%d", i), Parent: "s1", AgentRole: "researcher",
			Title: fmt.Sprintf("Standalone subtask %d", i), Status: "completed",
		})
	}
	v := ui.NewTester(a.summaryPanel, 336, 900)
	v.Frame()
	if !v.HasText(testTr(a, "subagents")) || !v.HasText("Standalone subtask 5") {
		t.Fatalf("subagent section should show first six rows: %v", v.Texts())
	}
	if v.HasText("Standalone subtask 6") || v.HasText("Standalone subtask 7") {
		t.Fatalf("rows beyond six should start collapsed: %v", v.Texts())
	}
	if err := v.Click(testTrf(a, "viewAllSubagentsFmt", 8)); err != nil {
		t.Fatalf("show-all button missing: %v texts=%v", err, v.Texts())
	}
	v.Frame()
	if !v.HasText("Standalone subtask 7") || !v.HasText(testTr(a, "showFewerSubagents")) {
		t.Fatalf("show-all should reveal remaining subagents: %v", v.Texts())
	}
	if err := v.Click(testTr(a, "showFewerSubagents")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if v.HasText("Standalone subtask 7") {
		t.Fatal("collapse should hide rows beyond six again")
	}
}

func TestRightSidebarTabBar(t *testing.T) {
	a := &app{host: "Local", sideOpen: true}
	a.init()
	v := ui.NewTester(func() { a.sidePanel(func() float32 { return 560 }) }, 560, 820)
	v.Frame()
	if _, ok := v.Find("Refresh sidebar"); ok {
		t.Fatal("refresh button must be removed from side tab bar")
	}
	if _, ok := v.Find("Close tab"); ok {
		t.Fatal("close button should be attached to its tab label, not standalone")
	}
	tabRect, ok := v.Find(testTr(a, "tabNew"))
	if !ok || tabRect.X < 20 {
		t.Fatalf("tab text missing: %+v", tabRect)
	}

	if err := v.Click(testTr(a, "newTab")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if len(a.sideTabs) != 2 || canonicalSideTab(a.sideTab) != "new:2" {
		t.Fatalf("new tab failed: tabs=%v active=%q", a.sideTabs, a.sideTab)
	}
	v.Frame()
	if err := v.Click(testTr(a, "closeTabKey") + "1"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if len(a.sideTabs) != 1 || canonicalSideTab(a.sideTab) != "new" || !a.sideOpen {
		t.Fatalf("close second tab failed: tabs=%v active=%q open=%v", a.sideTabs, a.sideTab, a.sideOpen)
	}
	if err := v.Click(testTr(a, "closeTabKey") + "0"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideOpen || len(a.sideTabs) != 0 {
		t.Fatalf("closing last tab should close sidebar: tabs=%v open=%v", a.sideTabs, a.sideOpen)
	}
}

func TestSummarySeparatesCachedInput(t *testing.T) {
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Title: "Cache display", Workspace: "demo", Model: "test-model", Status: "completed"},
			Usage:   ai.Usage{Input: 194300, CachedInput: 174200, Output: 4500},
		},
		summaryOpen: true,
	}
	v := ui.NewTester(a.view, 1400, 900)
	v.Frame()
	for _, want := range []string{"24.6k", "20.1k", "4.5k", testTr(a, "cachedShort"), "174.2k", "90%"} {
		if !v.HasText(want) {
			t.Fatalf("summary missing %q when cached input is present: %v", want, v.Texts())
		}
	}
}
