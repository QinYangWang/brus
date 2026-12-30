package desktop

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

type fakeGitClient struct {
	mu     sync.Mutex
	st     durable.GitStatus
	commit durable.GitCommitResult
	gotReq durable.GitCommitRequest
	gotWS  string
}

func (f *fakeGitClient) WorkspaceGitStatus(ctx context.Context, ws string) (durable.GitStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gotWS = ws
	return f.st, nil
}

func (f *fakeGitClient) WorkspaceGitCommit(ctx context.Context, ws string, req durable.GitCommitRequest) (durable.GitCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gotReq = req
	return f.commit, nil
}

func (f *fakeGitClient) lastCommit() (string, durable.GitCommitRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gotWS, f.gotReq
}

type gitClientAdapter struct {
	client.Client
	*fakeGitClient
}

func TestRightSidebarFileTreeDiffAndCommit(t *testing.T) {
	fc := &fakeGitClient{
		st: durable.GitStatus{
			IsRepo: true,
			Branch: "feature/sidebar",
			Tree:   []string{"src/app/main.go", "src/app/util.go", "README.md"},
			Files: []durable.GitFileChange{
				{Path: "src/app/main.go", Status: "M", Added: 1, Deleted: 1, Original: "package app\nold\n", Proposed: "package app\nnew\n"},
				{Path: "README.md", Status: "U", Added: 1, Original: "", Proposed: "# docs\n"},
			},
		},
		commit: durable.GitCommitResult{CommitSHA: "abcdef1234567890"},
	}
	queue := make(chan func(), 16)
	a := &app{
		host: "Local", chosen: true,
		c:                &gitClientAdapter{fakeGitClient: fc},
		sideOpen:         true,
		sideTab:          "files",
		sideTabs:         []string{"files"},
		sideShowFileList: true,
		dispatch:         func(fn func()) { queue <- fn },
	}
	a.init()
	a.snap.Session = durable.Session{ID: "s1", Workspace: "demo", Status: "completed"}
	v := ui.NewTester(func() { a.sidePanel(func() float32 { return 420 }) }, 420, 800)
	v.Frame()
	// Initial async git status load populates the tree.
	drainUntil := func(done func() bool) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case fn := <-queue:
				fn()
			default:
				time.Sleep(5 * time.Millisecond)
			}
			v.Frame()
			if done() {
				return
			}
		}
	}
	drainUntil(func() bool { return a.sideGit != nil && !a.sideGitLoading })

	// File tree shows changed files, branch, and commit scope toggle.
	for _, want := range []string{"main.go", "README.md", "feature/sidebar", translate(localeZhHans, "changedFiles")} {
		if !v.HasText(want) {
			t.Fatalf("file tree missing %q: %v", want, v.Texts())
		}
	}
	// Unchanged tree files only appear in testTr(a, "allFiles") mode.
	if v.HasText("util.go") {
		t.Fatalf("unchanged file shown in changed-only mode: %v", v.Texts())
	}
	if err := v.Click(translate(localeZhHans, "changedFiles")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.sideTreeAll || !v.HasText("util.go") {
		t.Fatalf("expected all-files mode to show util.go: %v", v.Texts())
	}
	if _, ok := v.Find(translate(localeZhHans, "fileTree") + ": src"); !ok {
		t.Fatalf("expected folder row: %v", v.Texts())
	}

	// Collapse top folder hides nested files, re-expand shows them again.
	if err := v.Click(translate(localeZhHans, "fileTree") + ": src"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.sideTreeCollapsed["src"] {
		t.Fatal("clicking folder should mark it collapsed")
	}
	if err := v.Click(translate(localeZhHans, "fileTree") + ": src"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideTreeCollapsed["src"] {
		t.Fatal("clicking folder again should expand it")
	}

	// Clicking a git-changed file opens its diff view.
	if err := v.Click("src/app/main.go"); err != nil {
		t.Fatalf("click main.go: %v texts=%v", err, v.Texts())
	}
	v.Frame()
	if a.sideShowFileList || a.sideDiffPath != "src/app/main.go" || a.sideFileDiff == nil {
		t.Fatalf("expected git diff view open: showList=%v diffPath=%q", a.sideShowFileList, a.sideDiffPath)
	}
	if !v.HasText("src/app/main.go") || !v.HasText("+1") {
		t.Fatalf("diff toolbar missing path or totals: %v", v.Texts())
	}
	if err := v.Click(translate(localeZhHans, "fileList")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.sideShowFileList {
		t.Fatal("file list toggle should return to file tree")
	}

	// Commit box: enter message and click Commit.
	a.commitInputSig().Set("feat: update main")
	v.Frame()
	if err := v.Click(translate(localeZhHans, "commit")); err != nil {
		t.Fatalf("commit button click failed: %v texts=%v", err, v.Texts())
	}
	// Async commit runs on a goroutine; drain UI callbacks on test goroutine.
	drainUntil(func() bool { return !a.sideGitBusy && (a.sideGitNotice != "" || a.sideGitErr != "") })
	if a.sideGitErr != "" {
		t.Fatalf("commit failed: %s", a.sideGitErr)
	}
	gotWS, gotReq := fc.lastCommit()
	if gotReq.Message != "feat: update main" || gotWS != "demo" {
		t.Fatalf("unexpected commit request: ws=%q req=%+v", gotWS, gotReq)
	}
	if a.commitInputSig().Get() != "" || a.sideGitNotice == "" {
		t.Fatalf("expected cleared input and commit notice, got msg=%q notice=%q", a.commitInputSig().Get(), a.sideGitNotice)
	}
}
