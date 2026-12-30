package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestFilesAndReviewSplitPanels(t *testing.T) {
	a := &app{
		host:     "Local",
		chosen:   true,
		lang:     2,
		sideOpen: true,
		sideTab:  "files",
		sideTabs: []string{"files"},
	}
	a.init()
	a.diff = &editor.DiffState{Old: editor.NewBuffer("a\n"), New: editor.NewBuffer("a\nb\n"), Layout: editor.DiffUnified}
	a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
	a.sideGit = &durable.GitStatus{
		IsRepo: true,
		Branch: "main",
		Tree:   []string{"client/retry_test.go", "client/retry.go", "client/pending.go", "README.md"},
		Files: []durable.GitFileChange{
			{Path: "client/retry.go", Status: "M", Added: 2, Deleted: 1, Original: "old retry\n", Proposed: "git proposed retry body\n"},
		},
	}
	a.snap = durable.Snapshot{
		Session:  durable.Session{ID: "s1", Workspace: "demo", Status: "waiting", Model: "test-model"},
		Change:   &durable.Change{Path: "client/pending.go", Task: "task-1", Original: "a\n", Proposed: "a\nb\n"},
		Approval: "task-1",
		Tasks:    []durable.Task{{ID: "t1", Kind: "tool", State: "done", Path: "client/extra.go"}},
		Entries:  []durable.Entry{{Message: ai.NewUserMessage("--- Attachment \"client/retry_test.go\" ---\nretry test body content\n--- End of attachment ---")}},
	}
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 680 })
	}, 680, 860)
	v.Frame()

	if err := v.Click(testTr(a, "openFile")); err != nil {
		t.Fatalf("openFile button should open first workspace file: %v", err)
	}
	v.Frame()
	if a.sideSelectedFile == "" || a.sideView == nil {
		t.Fatalf("openFile did not populate preview: %q", a.sideSelectedFile)
	}

	if err := v.Click("client/retry.go"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if a.sideSelectedFile != "client/retry.go" || a.sideDiffPath != "" || a.sideFileDiff != nil {
		t.Fatalf("Files click touched review state: selected=%q diffPath=%q fileDiff=%v", a.sideSelectedFile, a.sideDiffPath, a.sideFileDiff != nil)
	}
	if a.sideView.Buffer.String() != "git proposed retry body\n" || !v.HasText("Code editor") {
		t.Fatalf("Files preview missing file content in Code editor: %q %v", a.sideView.Buffer.String(), v.Texts())
	}
	if _, ok := v.Find("client/retry_test.go"); !ok {
		t.Fatalf("workspace tree row missing alongside Files preview: %v", v.Texts())
	}
	if countAccessButton(v.AccessAll(), testTr(a, "approveOnce")) != 0 {
		t.Fatal("Files tab must not render sidebar approval buttons")
	}
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == testTr(a, "commit") {
			t.Fatal("Files tab must not render Commit button")
		}
	}

	if err := v.Click("client/retry_test.go"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if a.sideSelectedFile != "client/retry_test.go" || a.sideView.Buffer.String() != "retry test body content" {
		t.Fatalf("second preview did not replace first: %q %q", a.sideSelectedFile, a.sideView.Buffer.String())
	}
	if _, ok := v.Find("client/retry.go"); !ok {
		t.Fatal("workspace tree disappeared after selecting preview")
	}
	a.openSideFilesList()
	a.bump()
	v.Frame()
	if canonicalSideTab(a.sideTab) != "files" || a.sideSelectedFile != "client/retry_test.go" {
		t.Fatalf("openSideFilesList should open Files preserving preview: tab=%q selected=%q", a.sideTab, a.sideSelectedFile)
	}

	a.openSideTab("new")
	a.bump()
	v.Frame()
	a.openSideTab("files")
	a.bump()
	v.Frame()
	if a.sideView == nil || a.sideSelectedFile != "client/retry_test.go" {
		t.Fatalf("switching tabs lost Files preview: selected=%q view=%v", a.sideSelectedFile, a.sideView != nil)
	}
	if _, ok := v.Find("client/retry.go"); !ok {
		t.Fatalf("workspace tree missing after returning to Files tab: %v", v.Texts())
	}

	if err := v.Click(testTr(a, "moreActions")); err != nil {
		t.Fatalf("open preview menu: %v", err)
	}
	for range 4 {
		v.Frame()
	}
	if _, ok := v.Find(testTr(a, "copyPath")); !ok {
		t.Fatalf("Copy path menu item missing: %v", v.Texts())
	}
	if _, ok := v.Find(testTr(a, "copyContent")); !ok {
		t.Fatalf("Copy content menu item missing: %v", v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()

	a.sideTreeQuerySig(sideTreeWorkspace).Set("retry_test")
	a.bump()
	v.Frame()
	if _, ok := v.Find("README.md"); ok {
		t.Fatal("Files search query did not filter workspace tree")
	}
	if _, ok := v.Find("client/retry_test.go"); !ok {
		t.Fatal("Files search query hid matching row")
	}
	a.sideTreeQuerySig(sideTreeWorkspace).Set("")
	a.bump()
	v.Frame()

	a.openSideTab("review")
	a.bump()
	v.Frame()
	if canonicalSideTab(a.sideTab) != "review" || !a.sideShowingChange() {
		t.Fatalf("review tab/pending state mismatch: %q", a.sideTab)
	}
	if a.sideTreeQuerySig(sideTreeChanges).Peek() != "" {
		t.Fatal("Review tree query signal must be independent of Files query")
	}
	if !v.HasText("client/pending.go") || !v.HasText("client/retry.go") {
		t.Fatalf("Review changed tree missing changed paths: %v", v.Texts())
	}
	if _, ok := v.Find("client/retry_test.go"); ok {
		t.Fatalf("Review changed tree must not include unchanged workspace files: %v", v.Texts())
	}
	if _, ok := v.Find("client/extra.go"); ok {
		t.Fatal("Review changed tree must not include task noise")
	}
	if n := countAccessButton(v.AccessAll(), testTr(a, "approveOnce")); n != 1 {
		t.Fatalf("want exactly one Approve once in Review pending diff, got %d", n)
	}
	if err := v.Click(testTr(a, "proposal")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.panelSig.Peek() != 1 {
		t.Fatal("Proposal segment did not switch panelSig")
	}
	if err := v.Click(testTr(a, "diff")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.panelSig.Peek() != 0 {
		t.Fatal("Diff segment did not switch panelSig back")
	}

	if err := v.Click("client/retry.go"); err != nil {
		t.Fatalf("click git file in Review tree: %v", err)
	}
	v.Frame()
	if a.sideDiffPath != "client/retry.go" || a.sideFileDiff == nil {
		t.Fatalf("Review tree click did not open git diff: %q", a.sideDiffPath)
	}
	if a.sideSelectedFile != "client/retry_test.go" || a.sideView == nil {
		t.Fatal("opening review diff must not clear Files preview state")
	}
	if countAccessButton(v.AccessAll(), testTr(a, "approveOnce")) != 0 {
		t.Fatal("pure git file diff must not show session approval CTA in Review sidebar")
	}

	a.openSideTab("files")
	a.bump()
	v.Frame()
	if canonicalSideTab(a.sideTab) != "files" || a.sideView == nil || a.sideView.Buffer.String() != "retry test body content" || !v.HasText("Code editor") {
		t.Fatalf("switching back to Files lost preview: %q", a.sideSelectedFile)
	}
	if _, ok := v.Find("client/retry_test.go"); !ok {
		t.Fatal("Files tree must remain visible after restoring preview")
	}

	a.openSideTab("review")
	a.bump()
	v.Frame()
	if a.sideDiffPath != "client/retry.go" || a.sideFileDiff == nil || !strings.Contains(a.sideFileDiff.New.String(), "git proposed retry body") {
		t.Fatalf("review diff selection not preserved: %q", a.sideDiffPath)
	}
	if err := v.Click("client/pending.go"); err != nil {
		t.Fatalf("click pending change in Review tree: %v", err)
	}
	v.Frame()
	if a.sideDiffPath != "" || a.sideFileDiff != nil {
		t.Fatalf("pending path should clear sideDiffPath: %q", a.sideDiffPath)
	}
	if n := countAccessButton(v.AccessAll(), testTr(a, "approveOnce")); n != 1 {
		t.Fatalf("pending diff approval CTA count = %d, want 1", n)
	}

	if err := v.Click(testTr(a, "moreActions")); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		v.Frame()
	}
	if err := v.Click(testTr(a, "splitDiff")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.diff.Layout != editor.DiffSplit {
		t.Fatalf("split diff menu action did not update layout: %v", a.diff.Layout)
	}
	if err := v.Click(testTr(a, "moreActions")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		v.Frame()
	}
	if err := v.Click(testTr(a, "unifiedDiff")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.diff.Layout != editor.DiffUnified {
		t.Fatalf("unified diff menu action did not update layout: %v", a.diff.Layout)
	}
}

func TestSideFileBodyLocalContainment(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello workspace"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin.dat"), append([]byte("ab"), 0, 'c'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(strings.Repeat("x", 513*1024)), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{info: durable.Info{Workspaces: []string{dir}}, workspace: 0}
	a.init()
	if body, ok := a.fileBody("hello.txt"); !ok || body != "hello workspace" {
		t.Fatalf("local workspace file not loaded: %q %v", body, ok)
	}
	if _, ok := a.fileBody("../escape.txt"); ok {
		t.Fatal("escaping path must be rejected")
	}
	if _, ok := a.fileBody("bin.dat"); ok {
		t.Fatal("binary file with NUL must not be loaded as text")
	}
	if _, ok := a.fileBody("big.txt"); ok {
		t.Fatal("files over 512 KiB must be rejected")
	}
}

func TestMultiWorkspaceFilePreviewUsesSessionWorkspaceRoot(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirA, "shared.txt"), []byte("from project A"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "shared.txt"), []byte("from project B"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "only_in_b.go"), []byte("package projectb\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := &app{
		host:      "Local",
		chosen:    true,
		lang:      1,
		c:         stubRootsClient{roots: map[string]string{"projectA": dirA, "projectB": dirB}},
		info:      durable.Info{Workspaces: []string{"projectA", "projectB"}, Models: []string{"m1"}},
		workspace: 0,
		sessions: []durable.Session{
			{ID: "sess-a", Workspace: "projectA", Model: "m1"},
			{ID: "sess-b", Workspace: "projectB", Model: "m1"},
		},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "sess-b", Workspace: "projectB", Status: "completed"},
		},
	}
	a.init()

	a.openSideFilePreview("only_in_b.go")
	if a.sideView == nil || a.sideView.Buffer.String() != "package projectb\n" {
		t.Fatalf("expected file from projectB root, got %q", a.sideView.Buffer.String())
	}
	a.openSideFilePreview("shared.txt")
	if a.sideView == nil || a.sideView.Buffer.String() != "from project B" {
		t.Fatalf("read wrong project root: got %q, want projectB", a.sideView.Buffer.String())
	}
	a.openSideFilePreview(filepath.Join(dirB, "only_in_b.go"))
	if a.sideView == nil || a.sideView.Buffer.String() != "package projectb\n" {
		t.Fatalf("absolute in-workspace path failed to preview: %q", a.sideView.Buffer.String())
	}
	a.openSideFilePreview("./only_in_b.go")
	if a.sideView == nil || a.sideView.Buffer.String() != "package projectb\n" {
		t.Fatalf("./ relative path failed to preview: %q", a.sideView.Buffer.String())
	}

	a.workspace = 0
	a.applyLocation(navLocation{session: "sess-b"}, draftState{})
	if a.workspace != 1 {
		t.Fatalf("applyLocation did not sync a.workspace to sess.Workspace index: got %d, want 1", a.workspace)
	}
}

func TestLargeTextBinaryAndHistoricalWriteToolFilePreview(t *testing.T) {
	dir := t.TempDir()
	largeText := strings.Repeat("hello世界-line-0123456789\n", 26000)
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), []byte(largeText), 0o600); err != nil {
		t.Fatal(err)
	}
	over1MiB := strings.Repeat("a", (1<<20)-1) + "世tail"
	if err := os.WriteFile(filepath.Join(dir, "over1m.txt"), []byte(over1MiB), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "image.bin"), []byte{'P', 'N', 'G', 0, 1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}

	a := &app{
		host:      "Local",
		lang:      1,
		info:      durable.Info{Workspaces: []string{dir}},
		workspace: 0,
		snap: durable.Snapshot{
			Entries: []durable.Entry{
				{
					Message: ai.AssistantMessage{
						Role: "assistant",
						Content: []ai.ContentBlock{
							ai.NewToolCall("call-1", "write", map[string]any{
								"path":    "./sub/historical.go",
								"content": "package sub\n// v1\n",
							}),
						},
					},
				},
				{
					Message: ai.AssistantMessage{
						Role: "assistant",
						Content: []ai.ContentBlock{
							ai.NewToolCall("call-2", "write", map[string]any{
								"path":    "sub/historical.go",
								"content": "package sub\n// latest write\n",
							}),
						},
					},
				},
			},
		},
	}
	a.init()

	if _, ok := a.fileBody("large.txt"); ok {
		t.Fatal("fileBody must preserve <=512 KiB cap")
	}
	a.openSideFilePreview("large.txt")
	if a.sideView == nil || a.sideView.Buffer.String() != largeText {
		t.Fatalf("large >512KiB text file failed to preview cleanly: len=%d want=%d", len(a.sideView.Buffer.String()), len(largeText))
	}

	a.openSideFilePreview("over1m.txt")
	gotOver := a.sideView.Buffer.String()
	if len(gotOver) != (1<<20)-1 || strings.HasSuffix(gotOver, "\ufffd") {
		t.Fatalf("over1m.txt should trim cleanly at valid UTF-8 boundary (len=%d)", len(gotOver))
	}

	a.openSideFilePreview("image.bin")
	if a.sideView == nil || a.sideView.Buffer.String() != a.tr("fileBinaryPreview") {
		t.Fatalf("binary preview = %q, want %q", a.sideView.Buffer.String(), a.tr("fileBinaryPreview"))
	}

	a.openSideFilePreview("./sub/historical.go")
	if a.sideView == nil || a.sideView.Buffer.String() != "package sub\n// latest write\n" {
		t.Fatalf("historical write tool recovery failed: got %q", a.sideView.Buffer.String())
	}

	a.snap.Change = &durable.Change{Path: "empty_new.txt", Task: "t-empty", Existed: false, Original: "", Proposed: ""}
	a.openSideTab("review")
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 680 })
	}, 680, 860)
	v.Frame()
	if !v.HasText("A") || !v.HasText("empty_new.txt") {
		t.Fatalf("pending 0-byte newly created file missing status A in Review: %v", v.Texts())
	}
}

func TestLargeWorkspaceFileTreeDefaultCollapseAndExpand(t *testing.T) {
	tree := makeBenchTreePaths(250)
	a := &app{
		host:             "Local",
		chosen:           true,
		lang:             1,
		sideOpen:         true,
		sideTab:          "files",
		sideTabs:         []string{"files"},
		sideSelectedFile: "ai/core/file_0000.go",
		sideGit: &durable.GitStatus{
			IsRepo: true,
			Branch: "main",
			Tree:   tree,
		},
	}
	a.init()
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 680 })
	}, 680, 860)
	v.Frame()

	if _, ok := v.Find("ai/core/file_0000.go"); !ok {
		t.Fatalf("selectedPath ancestor should be auto-expanded: %v", v.Texts())
	}
	for _, p := range tree {
		if strings.HasPrefix(p, "tools/") {
			if _, ok := v.Find(p); ok {
				t.Fatalf("non-selected directory tools/ should start collapsed for >200 files, found %q", p)
			}
			break
		}
	}

	prevTreeSeq := a.sideTreeSeq
	if err := v.Click(a.tr("fileTree") + ": tools"); err != nil {
		t.Fatalf("click tools dir: %v", err)
	}
	v.Frame()
	if a.sideTreeSeq == prevTreeSeq || a.sideWorkspaceCollapsed["tools"] != false {
		t.Fatalf("clicking collapsed dir should set collapsed[tools]=false and bump sideTreeSeq: map=%v seq=%d", a.sideWorkspaceCollapsed, a.sideTreeSeq)
	}
}
