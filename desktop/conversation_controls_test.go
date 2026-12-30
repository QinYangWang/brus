package desktop

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestComposerViewActionsAndThinkingPersistence(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "preferences.json")
	a := &app{preferencesState: preferencesState{path: prefPath}, chosen: true, busy: true, lang: 1}
	a.init()
	ids := map[string]bool{}
	for _, item := range a.composerActions() {
		ids[item.ID] = true
	}
	for _, want := range []string{"find", "toggle-thinking", "expand-tools", "collapse-tools"} {
		if !ids[want] {
			t.Fatalf("composerActions missing %q", want)
		}
	}

	drawer := stateBool(a, "trace:r1:call:c1:drawer", false)
	think := stateBool(a, "trace:r1:reason-slot:0:think", false)
	a.invokeAction("expand-tools")
	if !drawer.Peek() || think.Peek() {
		t.Fatalf("expand-tools should open tool drawers only: drawer=%v think=%v", drawer.Peek(), think.Peek())
	}
	cs := conversationStateFor(a)
	if cs.toolExpandMode != 1 {
		t.Fatalf("toolExpandMode after expand = %d, want 1", cs.toolExpandMode)
	}
	a.invokeAction("collapse-tools")
	if drawer.Peek() {
		t.Fatal("collapse-tools did not close tool drawer")
	}
	if cs.toolExpandMode != 2 {
		t.Fatalf("toolExpandMode after collapse = %d, want 2", cs.toolExpandMode)
	}

	if !a.showThinkingBlocks() {
		t.Fatal("thinking should be visible by default")
	}
	a.invokeAction("toggle-thinking")
	if a.showThinkingBlocks() || !a.HideThinking {
		t.Fatal("toggle-thinking did not hide thinking")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		b := &app{preferencesState: preferencesState{path: prefPath}, lang: 1}
		b.restorePreferences()
		if b.HideThinking {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("HideThinking was not persisted to preferences.json")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestShowThinkingFiltersReasoningRows(t *testing.T) {
	a := &app{
		host:   "Local",
		chosen: true,
		info:   durable.Info{Workspaces: []string{"demo"}, Models: []string{"m1"}},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Model: "m1", Status: "completed"},
			Entries: []durable.Entry{
				{ID: 1, RunID: "r1", Message: ai.Message{Role: "user", Content: "solve"}},
				{ID: 2, RunID: "r1", Message: ai.Message{Role: "assistant", Content: "answer", Reasoning: "secret reasoning tokens"}},
			},
		},
		Verbose: true,
		lang:    1,
	}
	v := ui.NewTester(a.view, 1200, 860)
	v.SetLocale("en")
	v.Frame()
	if !v.HasText(testTr(a, "thoughtTitle")) {
		t.Fatalf("reasoning header missing by default: %v", v.Texts())
	}
	a.invokeAction("toggle-thinking")
	v.Frame()
	if v.HasText(testTr(a, "thoughtTitle")) {
		t.Fatalf("thinking header still visible after hiding thinking: %v", v.Texts())
	}
}

func TestConversationToolbarFindAndMenus(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "preferences.json")
	a := seededFindApp()
	a.preferencesState.path = prefPath
	v := ui.NewTester(a.view, 1240, 840)
	v.SetLocale("en")
	v.Frame()
	if err := v.Click("Find in conversation"); err != nil {
		t.Fatalf("click toolbar find: %v (%v)", err, v.Texts())
	}
	v.Frame()
	if !a.findOpen {
		t.Fatal("toolbar find button did not open find bar")
	}
	a.closeFindBar()
	v.Frame()

	if err := v.Click("Hide thinking"); err != nil {
		t.Fatalf("click hide thinking: %v", err)
	}
	v.Frame()
	if !a.HideThinking {
		t.Fatal("toolbar thinking toggle did not hide thinking")
	}
	if err := v.Click("Conversation view options"); err != nil {
		t.Fatalf("open view options menu: %v", err)
	}
	v.Frame()
	for _, label := range []string{"Expand all tool details", "Collapse all tool details"} {
		if !v.HasText(label) {
			t.Fatalf("menu item %q missing: %v", label, v.Texts())
		}
	}
}
