package desktop

import (
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func sampleFindTurns() []turnTrace {
	user0 := durable.Entry{ID: 1, Message: ai.Message{Role: "user", Content: "Refactor the Parser"}}
	ans0 := durable.Entry{ID: 2, Message: ai.Message{Role: "assistant", Content: "Done refactoring parser"}}
	user1 := durable.Entry{ID: 3, Message: ai.Message{Role: "user", Content: "Write tests"}}
	return []turnTrace{
		{
			RunID: "r1",
			User:  &user0,
			Parts: []turnPart{
				{Kind: partReasoning, ID: "reason-slot:0", Text: "parsing AST nodes"},
				{Kind: partNote, ID: "note:5", Text: "planning the change"},
				{Kind: partTool, ID: "call:c1", Call: ai.Call{ID: "c1", Function: ai.Function{Name: "read_file", Arguments: `{"path":"parser.go"}`}}},
			},
			Outputs: map[string]durable.Entry{
				"c1": {ID: 6, Message: ai.Message{Role: "tool", Content: "package parser\nfunc Parse(token string)"}},
			},
			Answer: &ans0,
		},
		{
			RunID: "r2",
			User:  &user1,
			Parts: []turnPart{
				{Kind: partExtraOutput, ID: "entry:42", Extra: durable.Entry{ID: 42, Message: ai.Message{Role: "tool", Content: "FAIL: TestToken"}}},
			},
		},
	}
}

func TestFindConversationMatchesAcrossRoles(t *testing.T) {
	turns := sampleFindTurns()
	if got := findConversationMatches(turns, ""); len(got) != 0 {
		t.Fatalf("empty query matched: %v", got)
	}
	if got := findConversationMatches(turns, "   "); len(got) != 0 {
		t.Fatalf("whitespace query matched: %v", got)
	}
	got := findConversationMatches(turns, "PARSER")
	// user bubble, parser.go call args, parser output? (tool row is one match), answer
	if len(got) != 3 {
		t.Fatalf("PARSER matches = %+v, want 3", got)
	}
	if got[0].Kind != "user" || got[0].TurnIndex != 0 || got[len(got)-1].Kind != "answer" {
		t.Fatalf("unexpected match ordering: %+v", got)
	}
	assertKinds := func(query string, wantKinds ...string) {
		t.Helper()
		ms := findConversationMatches(turns, query)
		if len(ms) != len(wantKinds) {
			t.Fatalf("query %q kinds len = %d (%+v), want %d", query, len(ms), ms, len(wantKinds))
		}
		for i, k := range wantKinds {
			if ms[i].Kind != k {
				t.Fatalf("query %q match %d kind = %s, want %s", query, i, ms[i].Kind, k)
			}
		}
	}
	assertKinds("ast nodes", "reasoning")
	assertKinds("planning", "note")
	assertKinds("read_file", "tool")
	assertKinds("FAIL: testtoken", "output")
	assertKinds("does-not-exist", []string{}...)
}

func seededFindApp() *app {
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"m1"}},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Title: "Find session", Workspace: "demo", Model: "m1", Status: "completed"},
			Entries: []durable.Entry{
				{ID: 1, RunID: "r1", Message: ai.Message{Role: "user", Content: "alpha one"}},
				{ID: 2, RunID: "r1", Message: ai.Message{Role: "assistant", Content: "alpha two", Reasoning: "alpha think"}},
				{ID: 3, RunID: "r2", Message: ai.Message{Role: "user", Content: "other prompt"}},
				{ID: 4, RunID: "r2", Message: ai.Message{Role: "assistant", Content: "beta alpha"}},
			},
		},
	}
	a.init()
	return a
}

func TestFindStepWrapAroundCounterAndJump(t *testing.T) {
	a := seededFindApp()
	a.openFindBar()
	a.findQuery = "alpha"
	setSig(a.findQuerySig, "alpha")
	a.onFindQueryChanged()

	if got := len(a.findMatches()); got != 4 {
		t.Fatalf("expected 4 alpha matches, got %d", got)
	}
	if a.findCounterText() != "1/4" {
		t.Fatalf("initial counter = %s, want 1/4", a.findCounterText())
	}
	var jumped []int
	a.jumpToTurn = func(i int) { jumped = append(jumped, i) }
	a.stepFind(1)
	if a.findIndex != 1 || a.findCounterText() != "2/4" {
		t.Fatalf("after next: idx=%d counter=%s", a.findIndex, a.findCounterText())
	}
	a.stepFind(1)
	a.stepFind(1)
	if a.findIndex != 3 || a.findCounterText() != "4/4" {
		t.Fatalf("expected index 3, got %d", a.findIndex)
	}
	a.stepFind(1)
	if a.findIndex != 0 || a.findCounterText() != "1/4" {
		t.Fatalf("next did not wrap around: idx=%d counter=%s", a.findIndex, a.findCounterText())
	}
	a.stepFind(-1)
	if a.findIndex != 3 || a.findCounterText() != "4/4" {
		t.Fatalf("prev did not wrap around: idx=%d counter=%s", a.findIndex, a.findCounterText())
	}
	if len(jumped) == 0 || jumped[0] != 0 {
		t.Fatalf("jumpToTurn was not called with selected turn: %v", jumped)
	}
	matches := a.cachedFindMatches()
	last := matches[a.findIndex]
	if last.RunID != "r2" || jumped[len(jumped)-1] != last.TurnIndex {
		t.Fatalf("last jump turn mismatch: jumped=%v match=%+v", jumped, last)
	}

	a.findQuery = "zzz-missing"
	setSig(a.findQuerySig, "zzz-missing")
	a.onFindQueryChanged()
	a.stepFind(1)
	if a.findIndex != 0 || a.findCounterText() != "0/0" || a.findHasMatches() {
		t.Fatalf("no-match state invalid: idx=%d counter=%s", a.findIndex, a.findCounterText())
	}

	a.findQuery = "alpha"
	setSig(a.findQuerySig, "alpha")
	a.onFindQueryChanged()
	a.stepFind(1)
	beforeFocus := a.composerFocusSig.Peek()
	a.closeFindBar()
	if a.findOpen || a.findOpenSig.Peek() || a.findQuery != "" || a.findQuerySig.Peek() != "" || a.findIndex != 0 {
		t.Fatalf("closeFindBar did not reset state: open=%v q=%q idx=%d", a.findOpen, a.findQuery, a.findIndex)
	}
	if a.findCounterText() != "0/0" {
		t.Fatalf("counter after close = %s", a.findCounterText())
	}
	if a.composerFocusSig.Peek() <= beforeFocus {
		t.Fatal("closeFindBar did not request composer focus")
	}
}

func TestFindShortcutOpensBarAndEscRestoresComposer(t *testing.T) {
	a := seededFindApp()
	v := ui.NewTester(a.view, 1200, 840)
	v.SetLocale("en")
	v.Frame()
	v.Key(ui.Cmd, ui.KeyF)
	v.Frame()
	if !a.findOpenSig.Peek() {
		t.Fatal("Cmd+F did not open find bar")
	}
	if !v.HasText("0/0") {
		t.Fatalf("find counter 0/0 not rendered: %v", v.Texts())
	}
	if err := v.Click("Find query"); err != nil {
		t.Fatal(err)
	}
	v.Type("alpha")
	v.Frame()
	if a.findQuerySig.Peek() != "alpha" || a.findCounterText() == "0/0" {
		t.Fatalf("typing query did not update matches: q=%q counter=%s", a.findQuerySig.Peek(), a.findCounterText())
	}
	totalCounter := a.findCounterText()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if a.findCounterText() == totalCounter {
		t.Fatalf("Enter did not advance match: %s -> %s", totalCounter, a.findCounterText())
	}
	v.Key(ui.Shift, ui.KeyEnter)
	v.Frame()
	if a.findCounterText() != totalCounter {
		t.Fatalf("Shift+Enter did not return to previous match: %s", a.findCounterText())
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.findOpenSig.Peek() {
		t.Fatal("Esc did not close find bar")
	}
	if v.HasText("0/0") {
		t.Fatal("find bar counter still visible after Esc")
	}
	if !v.Focused("Message") {
		t.Fatalf("composer did not regain focus after closing find; focused label Message")
	}
}
