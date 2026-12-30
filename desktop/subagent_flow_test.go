package desktop

import (
	"testing"
	"time"

	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/egoist/mygo/ui"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
)

func seedSubagentFlowApp() *app {
	now := time.Now().Unix()
	parent := durable.Session{ID: "s1", Workspace: "brus", Title: "Fix retries", Model: "openai/gpt-4.1", Status: "completed", Run: "r1"}
	child1 := durable.Session{ID: "sub1", Parent: "s1", Workspace: "brus", Title: "Child · Debug SSE disconnects", Model: "openai/gpt-4.1", Status: "completed", Run: "cr1"}
	child2 := durable.Session{ID: "sub2", Parent: "s1", Workspace: "brus", Title: "Child · Check cache keys", Model: "openai/gpt-4.1", Status: "running", Run: "cr2"}
	a := &app{
		host: "Local", chosen: true, lang: 2, Verbose: true,
		info:     durable.Info{Workspaces: []string{"brus"}, Models: []string{"openai/gpt-4.1"}},
		sessions: []durable.Session{parent, child1, child2},
	}
	a.snap = durable.Snapshot{
		Session: parent,
		Tasks: []durable.Task{
			{ID: "t-del1", Kind: "tool", State: "done", CallID: "dc1", Child: "sub1", Created: now - 65, Finished: now - 5},
			{ID: "t-del2", Kind: "tool", State: "children", CallID: "dc2", Child: "sub2", Created: now - 20},
		},
		Entries: []durable.Entry{
			{ID: 1, RunID: "r1", Status: "completed", Created: now - 120, Finished: now - 90, Message: ai.Message{Role: "user", Content: "Investigate connection"}},
			{ID: 2, RunID: "r1", Status: "completed", Created: now - 118, Finished: now - 110, Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "dc1", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"Debug SSE disconnects"}`}}}}},
			{ID: 3, RunID: "r1", Status: "completed", Created: now - 10, Finished: now - 5, Message: ai.Message{Role: "tool", CallID: "dc1", Content: "Subagent conclusion: SSE reconnect interval too long"}},
			{ID: 4, RunID: "r1", Status: "completed", Created: now - 4, Finished: now - 1, Message: ai.Message{Role: "assistant", Content: "Initial investigation complete."}},
		},
	}
	return a
}

func TestSubagentTimelineEventRowFlow(t *testing.T) {
	a := seedSubagentFlowApp()
	v := conversationTester(a, 1100, 800)
	v.Frame()
	v.Frame()

	if !v.HasText("Debug SSE disconnects") || !v.HasText(testTr(a, "statusCompleted")) {
		t.Fatalf("subagent event row missing title/status: %v", v.Texts())
	}
	for _, txt := range v.Texts() {
		if txt == "delegate" {
			t.Fatalf("raw delegate tool name should not render as row label: %v", v.Texts())
		}
	}

	if err := v.Click(testTr(a, "subagentToggleResult")); err != nil {
		t.Fatalf("expand button missing: %v texts=%v", err, v.Texts())
	}
	v.Frame()
	if !v.HasText("SSE reconnect interval too long") {
		t.Fatalf("expanded subagent result not visible: %v", v.Texts())
	}

	if err := v.Click("Debug SSE disconnects"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.snap.Session.ID != "sub1" {
		t.Fatalf("clicking subagent row should open child session, got %q", a.snap.Session.ID)
	}
}

func TestSubagentRunningBarFlow(t *testing.T) {
	a := seedSubagentFlowApp()
	v := conversationTester(a, 1100, 800)
	v.Frame()
	v.Frame()

	if !v.HasText(testTr(a, "subagentRunningOne")) {
		t.Fatalf("running bar missing: %v", v.Texts())
	}
	if err := v.Click(testTr(a, "subagentRunningOne")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.subagentCapsuleOpen.Peek() || !v.HasText("Check cache keys") {
		t.Fatalf("running popover should list running subagent: open=%v texts=%v", a.subagentCapsuleOpen.Peek(), v.Texts())
	}

	// A background rev bump must not tear down or close the open popover.
	histBefore := len(a.history)
	a.bump()
	v.Frame()
	if !a.subagentCapsuleOpen.Peek() || !v.HasText("Check cache keys") {
		t.Fatal("rev bump should keep running popover open")
	}

	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.subagentCapsuleOpen.Peek() {
		t.Fatal("Escape should close running popover")
	}
	if a.snap.Session.ID != "s1" || len(a.history) != histBefore {
		t.Fatalf("popover Escape should not navigate: session=%q history=%d", a.snap.Session.ID, len(a.history))
	}
}

func TestSubagentElapsedTicksLive(t *testing.T) {
	a := seedSubagentFlowApp()
	created := time.Now().Unix() - 10
	a.snap.Entries[1].Message.Calls = append(a.snap.Entries[1].Message.Calls,
		ai.Call{ID: "dc2", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"Background run test"}`}})
	a.snap.Tasks[1] = durable.Task{ID: "t-del2", Kind: "tool", State: "children", CallID: "dc2", Child: "sub2", Created: created}

	v := conversationTester(a, 1100, 800)
	v.Frame()
	v.Frame()
	before := a.subagentClock.Peek()
	wantBefore := formatSubagentElapsed(created, 0, time.Unix(before, 0))
	if !v.HasExactText(wantBefore) {
		t.Fatalf("initial elapsed %q missing: %v", wantBefore, v.Texts())
	}
	v.Advance(3 * time.Second)
	wantAfter := formatSubagentElapsed(created, 0, time.Unix(before+3, 0))
	if a.subagentClock.Peek() != before+3 || !v.HasExactText(wantAfter) {
		t.Fatalf("elapsed did not advance by 3s: clock=%d want %q texts=%v", a.subagentClock.Peek(), wantAfter, v.Texts())
	}
}

func TestSubagentStatusBarBackAndShortcut(t *testing.T) {
	a := seedSubagentFlowApp()
	a.snap = durable.Snapshot{
		Session: a.sessions[1], // sub1, Parent == "s1"
	}
	v := conversationTester(a, 1100, 800)
	v.Frame()
	v.Frame()

	for _, want := range []string{testTr(a, "mainSession"), "Esc", "gpt-4.1"} {
		if !v.HasText(want) {
			t.Fatalf("child status bar missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click(testTr(a, "mainSession")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.snap.Session.ID != "s1" {
		t.Fatalf("back button should return to parent, got %q", a.snap.Session.ID)
	}

	a.openSession("sub1")
	v.Frame()
	v.Frame()
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.snap.Session.ID != "s1" {
		t.Fatalf("Escape on child session should return to parent, got %q texts=%v", a.snap.Session.ID, v.Texts())
	}

	a.openSession("sub1")
	v.Frame()
	a.recording = "nav"
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.snap.Session.ID != "sub1" {
		t.Fatal("Escape must not navigate while recording shortcut")
	}
}

func TestSubagentOpenCodePreviews(t *testing.T) {
	mkSeed := func() *app {
		now := time.Now().Unix()
		b := &app{host: "Local", chosen: true, summaryOpen: true, Verbose: true}
		seedRedesignShell(b)
		b.sessions[4].Title = "Child · Retry policy audit"
		b.sessions[5].Title = "Child · Backoff unit tests"
		b.snap = durable.Snapshot{
			Session: durable.Session{ID: "s1", Workspace: "brus", Title: "Fix retry backoff in HTTP client", Status: "completed", Model: b.info.Models[0], Run: "r1"},
			Usage:   ai.Usage{Input: 18420, Output: 2130},
			Change:  &durable.Change{Path: "client/client.go", Original: "a\nb\n", Proposed: "a\nc\nb\nd\n"},
			Tasks: []durable.Task{
				{ID: "t1", Kind: "tool", State: "done", Path: "client/client.go"},
				{ID: "t2", Kind: "tool", State: "done", Path: "client/retry_test.go"},
				{ID: "tc1", Kind: "tool", State: "done", CallID: "del-1", Child: "sub1", Created: now - 70, Finished: now - 25},
				{ID: "tc2", Kind: "tool", State: "children", CallID: "del-2", Child: "sub2", Created: now - 14},
			},
			Entries: []durable.Entry{
				{ID: 1, RunID: "r1", Status: "completed", Created: now - 120, Finished: now - 118, Message: ai.Message{Role: "user", Content: "Audit the retry backoff change and add focused tests."}},
				{ID: 2, RunID: "r1", Status: "completed", Created: now - 117, Finished: now - 100, Message: ai.Message{Role: "assistant", Calls: []ai.Call{
					{ID: "g1", Function: ai.Function{Name: "grep", Arguments: `{"query":"do(ctx","path":"client"}`}},
					{ID: "del-1", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"Audit retry policy and edge cases in client backoff"}`}},
					{ID: "del-2", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"Write unit tests for backoff timer"}`}},
				}}},
				{ID: 3, RunID: "r1", Status: "completed", Created: now - 110, Finished: now - 109, Message: ai.Message{Role: "tool", CallID: "g1", Content: "client/client.go:24"}},
				{ID: 4, RunID: "r1", Status: "completed", Created: now - 70, Finished: now - 25, Message: ai.Message{Role: "tool", CallID: "del-1", Content: "Checked retry policy across 5 edge cases; capped backoff and jitter are safe."}},
				{ID: 5, RunID: "r1", Status: "running", Created: now - 10, Message: ai.Message{Role: "assistant", Content: "I delegated a read-only retry audit and a unit-test pass; the unit-test agent is still running in the background."}},
			},
		}
		return b
	}

	for _, dark := range []bool{false, true} {
		suffix := ""
		if dark {
			suffix = "-dark"
		}
		saveDesktopPreview(t, "subagent-opencode-summary"+suffix, func() *ui.Tester {
			b := mkSeed()
			pv := newDesktopTester(b, dark)
			pv.SetScale(2)
			return pv
		})
		saveDesktopPreview(t, "subagent-opencode-capsule"+suffix, func() *ui.Tester {
			b := mkSeed()
			b.summaryOpen = false
			b.init()
			b.subagentCapsuleOpen.Set(true)
			pv := newDesktopTester(b, dark)
			pv.SetScale(2)
			return pv
		})
		saveDesktopPreview(t, "subagent-opencode-child"+suffix, func() *ui.Tester {
			b := mkSeed()
			b.summaryOpen = false
			child := b.sessions[4]
			b.snap.Session = child
			b.snap.Tasks = nil
			b.snap.Entries = []durable.Entry{
				{ID: 21, RunID: child.Run, Status: "completed", Created: time.Now().Unix() - 40, Finished: time.Now().Unix() - 38, Message: ai.Message{Role: "user", Content: "Audit retry policy and edge cases in client backoff"}},
				{ID: 22, RunID: child.Run, Status: "completed", Created: time.Now().Unix() - 10, Finished: time.Now().Unix() - 1, Message: ai.Message{Role: "assistant", Content: "Checked retry policy across 5 edge cases; capped backoff and jitter are safe."}},
			}
			pv := newDesktopTester(b, dark)
			pv.SetScale(2)
			return pv
		})
	}

	// Non-preview assertions run in normal test runs as a regression check.
	b := mkSeed()
	v := newDesktopTester(b, false)
	v.Frame()
	for _, want := range []string{"Audit retry policy and edge cases in client backoff", "1 subagent running", "Retry policy audit", "Backoff unit tests"} {
		if !v.HasText(want) {
			t.Fatalf("preview screen missing %q: %v", want, v.Texts())
		}
	}

	// Left sidebar omits child sessions entirely, while Summary still lists them.
	bSide := mkSeed()
	bSide.summaryOpen = false
	bSide.sessions[4].Title = "Child · SidebarHiddenAlpha"
	vSide := newDesktopTester(bSide, false)
	vSide.Frame()
	if vSide.HasText("SidebarHiddenAlpha") {
		t.Fatalf("child session must not appear in left sidebar: %v", vSide.Texts())
	}
}

func TestSideOpenCodePreviews(t *testing.T) {
	mk := func(tab string) *app {
		b := &app{host: "Local", chosen: true, sideOpen: true, sideTab: tab, sideTabs: []string{tab}}
		seedRedesignShell(b)
		seedRedesignReview(b)
		if tab == "files" {
			b.sideShowFileList = true
		}
		return b
	}
	for _, dark := range []bool{false, true} {
		suffix := ""
		if dark {
			suffix = "-dark"
		}
		saveDesktopPreview(t, "side-opencode-files"+suffix, func() *ui.Tester {
			b := mk("files")
			pv := newDesktopTester(b, dark)
			pv.SetScale(2)
			return pv
		})
		saveDesktopPreview(t, "side-opencode-review"+suffix, func() *ui.Tester {
			b := mk("files")
			b.sideShowFileList = false
			pv := newDesktopTester(b, dark)
			pv.SetScale(2)
			return pv
		})
		saveDesktopPreview(t, "side-opencode-terminal"+suffix, func() *ui.Tester {
			b := mk("terminal")
			b.newTerminal = func(dir string) (*dcomp.TerminalSession, error) {
				return dcomp.NewMockTerminalSession("zsh — brus", dir, "Ghostty terminal ready (mocked in headless test).\n$ go test ./...\nok  github.com/QinYangWang/brus/desktop  3.21s", nil), nil
			}
			pv := newDesktopTester(b, dark)
			pv.SetScale(2)
			return pv
		})
	}
}
