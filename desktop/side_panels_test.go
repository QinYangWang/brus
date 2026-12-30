package desktop

import (
	"testing"

	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestFilesAndReviewContextStyle(t *testing.T) {
	a := &app{host: "Local", chosen: true, lang: 2, sideOpen: true, sideTab: "files", sideTabs: []string{"files"}, sideShowFileList: true}
	a.init()
	a.diff = &editor.DiffState{Old: editor.NewBuffer("a\n"), New: editor.NewBuffer("a\nb\n"), Layout: editor.DiffUnified}
	a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
	a.snap = durable.Snapshot{
		Session:  durable.Session{ID: "s1", Workspace: "demo", Status: "waiting", Model: "test-model"},
		Change:   &durable.Change{Path: "client/retry.go", Original: "a\n", Proposed: "a\nb\n"},
		Approval: "task-1",
		Tasks: []durable.Task{
			{ID: "t1", Kind: "tool", State: "done", Path: "client/extra.go"},
			{ID: "t2", Kind: "tool", State: "done", Path: "client/retry.go"},
		},
	}
	v := ui.NewTester(func() { a.sidePanel(func() float32 { return 420 }) }, 420, 800)
	v.Frame()

	for _, want := range []string{"client/retry.go", "client/extra.go", "+1"} {
		if !v.HasText(want) {
			t.Fatalf("file list missing %q: %v", want, v.Texts())
		}
	}
	// OpenCode file tree marks pending change with a change letter (M) and shows line stats.
	if !v.HasExactText("M") {
		t.Fatalf("expected M change-letter badge on pending change row: %v", v.Texts())
	}
	// List view must not duplicate approval buttons (inline strip above composer owns that).
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == testTr(a, "approveOnce") {
			t.Fatal("list view should not duplicate Approve once button")
		}
	}

	// Open file from list, then return via back control, then open pending change diff.
	if err := v.Click("client/extra.go"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideSelectedFile != "client/extra.go" {
		t.Fatalf("selected file = %q", a.sideSelectedFile)
	}
	if err := v.Click(testTr(a, "backToFiles")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideSelectedFile != "" || !a.sideShowFileList {
		t.Fatalf("back should return to files list: selected=%q list=%v", a.sideSelectedFile, a.sideShowFileList)
	}
	if err := v.Click("client/retry.go"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideShowFileList {
		t.Fatal("clicking pending change row should open diff review")
	}

	// OpenCode Review toolbar: fileList toggle, +N -M totals, Diff/Proposal segments, path strip.
	if !v.HasText("+1") || !v.HasText("client/retry.go") {
		t.Fatalf("review toolbar missing totals/path: %v", v.Texts())
	}
	if err := v.Click(testTr(a, "proposal")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.panelSig.Peek() != 1 {
		t.Fatalf("Proposal tab not selected: %d", a.panelSig.Peek())
	}
	if err := v.Click(testTr(a, "fileList")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.sideShowFileList {
		t.Fatal("fileList button should open list view")
	}
}
